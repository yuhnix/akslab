package engine

import (
	"context"
	"encoding/json"
	"fmt"

	k8s "k8s.io/client-go/kubernetes"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/schema"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/validation"
)

// usable returns the scenario of a session the learner can work in.
func (e *Engine) usable(s *session.Session) (*catalog.Scenario, error) {
	if s.Expired(e.now()) && !s.Terminal() {
		return nil, fmt.Errorf("%w at %s; run `akslab destroy` to verify its removal", ErrExpired, s.ExpiresAt.Local().Format("15:04"))
	}
	if !s.Usable() {
		return nil, fmt.Errorf("%w: %s is %s", ErrNotReady, s.ID, s.State)
	}
	sc, err := e.Catalog.Get(s.ScenarioID)
	if err != nil {
		return nil, err
	}
	if sc.Hash != s.ScenarioHash {
		return nil, fmt.Errorf("session %s was created with another version of %s; destroy it and start again", s.ID, s.ScenarioID)
	}
	return sc, nil
}

// ScenarioOf returns the scenario of a usable session.
func (e *Engine) ScenarioOf(s *session.Session) (*catalog.Scenario, error) { return e.usable(s) }

// Check validates the learner's solution and records the report.
func (e *Engine) Check(ctx context.Context, s *session.Session) (*validation.Report, error) {
	unlock, err := e.Store.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	sc, err := e.usable(s)
	if err != nil {
		return nil, err
	}
	if s.State == session.Checking { // an earlier check was interrupted
		if err := e.move(s, session.Ready, ""); err != nil {
			return nil, err
		}
	}
	var kube k8s.Interface
	if sc.Spec.StartsEmpty {
		kube = e.connectBuilt(ctx, s, sc)
	} else if kube, err = e.connect(ctx, s, sc, false); err != nil {
		return nil, err
	}
	if err := e.move(s, session.Checking, ""); err != nil {
		return nil, err
	}
	rep := validation.Run(ctx, validation.Target{Scenario: sc, Outputs: *s.Outputs, Azure: e.Cloud, Kube: kube, Location: s.Location, KubernetesVersion: s.KubernetesVersion,
		NodeVMSize: s.NodeVMSize, AuthorizedIPRanges: e.Config.Safety.AuthorizedIPRanges})
	next := session.Ready
	if rep.Complete {
		next = session.Completed
	}
	raw, err := json.Marshal(rep)
	if err == nil {
		err = schema.ValidateJSON(schema.Report, raw)
	}
	if err != nil {
		return nil, fmt.Errorf("validation report: %w", err)
	}
	s.LastReport = raw
	if err := e.move(s, next, ""); err != nil {
		return nil, err
	}
	_ = e.Store.Log(s, fmt.Sprintf("Check finished with %d/%d", rep.Score, rep.MaxScore))
	return &rep, nil
}

// Hint reveals the next hint, or repeats the last one.
func (e *Engine) Hint(s *session.Session) (text string, number, total int, err error) {
	sc, err := e.usable(s)
	if err != nil {
		return "", 0, 0, err
	}
	hints, err := sc.Hints()
	if err != nil {
		return "", 0, 0, err
	}
	if s.HintsRevealed < len(hints) {
		s.HintsRevealed++
		if err := e.Store.Save(s); err != nil {
			return "", 0, 0, err
		}
	}
	return hints[s.HintsRevealed-1], s.HintsRevealed, len(hints), nil
}

// Solution reveals the reference solution and records that.
func (e *Engine) Solution(s *session.Session) (string, error) {
	sc, err := e.usable(s)
	if err != nil {
		return "", err
	}
	s.SolutionRevealed = true
	if err := e.Store.Save(s); err != nil {
		return "", err
	}
	return sc.Solution()
}
