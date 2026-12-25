package web

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/engine"
	"github.com/yuhnix/akslab/internal/pricing"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
)

type scenarioView struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Category       string   `json:"category"`
	Difficulty     string   `json:"difficulty"`
	Mode           string   `json:"mode"`
	Status         string   `json:"status"`
	Summary        string   `json:"summary"`
	Minutes        int      `json:"minutes"`
	Infrastructure string   `json:"infrastructure"`
	CostClass      string   `json:"costClass"`
	DefaultTTL     int      `json:"defaultTtl"`
	MaximumTTL     int      `json:"maximumTtl"`
	Backends       []string `json:"backends"`
}

func (s *Server) catalog(*http.Request) (any, error) {
	list := []scenarioView{}
	for _, sc := range s.lab.Scenarios() {
		m, sp := sc.Metadata, sc.Spec
		list = append(list, scenarioView{
			ID: m.ID, Title: m.Title, Category: m.Category, Difficulty: m.Difficulty, Mode: m.Mode, Status: m.Status, Summary: m.Summary,
			Minutes: sp.EstimatedMinutes, Infrastructure: sp.Infrastructure.Summary, CostClass: sp.Limits.CostClass,
			DefaultTTL: sp.Limits.DefaultTTLMinutes, MaximumTTL: sp.Limits.MaximumTTLMinutes, Backends: sp.Backends,
		})
	}
	return map[string]any{"info": s.lab.Info(), "scenarios": list}, nil
}

type planView struct {
	ID                string            `json:"id"`
	Scenario          string            `json:"scenario"`
	Backend           string            `json:"backend"`
	Minutes           int               `json:"minutes"`
	KubernetesVersion string            `json:"kubernetesVersion"`
	Subscription      string            `json:"subscription"`
	Location          string            `json:"location"`
	Estimate          *pricing.Estimate `json:"estimate"`
	MonthSoFarEUR     float64           `json:"monthSoFarEur"`
	OverSessionLimit  bool              `json:"overSessionLimit"`
	OverMonthlyBudget bool              `json:"overMonthlyBudget"`
	Warnings          []string          `json:"warnings"`
}

// servicePlanView is what an installation of the expiry service costs and creates.
type servicePlanView struct {
	ID           string            `json:"id"`
	Backend      string            `json:"backend"`
	Location     string            `json:"location"`
	Subscription string            `json:"subscription"`
	Update       bool              `json:"update"`
	Budget       int               `json:"budget"`
	Emails       []string          `json:"emails"`
	Estimate     *pricing.Estimate `json:"estimate"` // per month
}

// activeView is everything about the session in progress. Hints and the solution
// are present only after they were revealed.
type activeView struct {
	ID         string          `json:"id"`
	Scenario   string          `json:"scenario"`
	Backend    string          `json:"backend"`
	State      session.State   `json:"state"`
	Reason     string          `json:"reason,omitempty"`
	ExpiresAt  time.Time       `json:"expiresAt"`
	Expired    bool            `json:"expired"`
	Usable     bool            `json:"usable"`
	Estimate   float64         `json:"estimateEur"`
	Groups     []string        `json:"resourceGroups"`
	Report     json.RawMessage `json:"report,omitempty"`
	Ticket     string          `json:"ticket,omitempty"`
	Hints      []string        `json:"hints"`
	HintsTotal int             `json:"hintsTotal"`
	Solution   string          `json:"solution,omitempty"`
	Variables  [][2]string     `json:"variables"`
	Private    bool            `json:"private"`
	Steps      []stepView      `json:"steps,omitempty"` // of a tutorial
	StepsDone  int             `json:"stepsDone"`
	Events     []store.Event   `json:"events"`
}

// stepView is one step of a tutorial, as HTML.
type stepView struct {
	Title    string `json:"title"`
	Text     string `json:"text"`
	Commands string `json:"commands"`
}

type progress struct {
	Attempts int `json:"attempts"`
	Best     int `json:"best"`
}

type stateView struct {
	Job         *job                `json:"job"`
	Plan        *planView           `json:"plan"`
	ServicePlan *servicePlanView    `json:"servicePlan"`
	Service     Service             `json:"service"`
	Session     *activeView         `json:"session"`
	Progress    map[string]progress `json:"progress"`
}

// sessions returns the session that still exists, and all of them.
func (s *Server) sessions() (active *session.Session, all []*session.Session, err error) {
	all, err = s.lab.Sessions()
	for _, x := range all {
		if !x.Terminal() {
			return x, all, err
		}
	}
	return nil, all, err
}

func (s *Server) state(*http.Request) (any, error) {
	active, all, err := s.sessions()
	if err != nil {
		return nil, err
	}
	out := stateView{Progress: map[string]progress{}}
	if out.Service, err = s.lab.Service(); err != nil {
		return nil, err
	}
	for _, x := range all {
		p := out.Progress[x.ScenarioID]
		p.Attempts++
		var rep struct{ Score int }
		if len(x.LastReport) > 0 && json.Unmarshal(x.LastReport, &rep) == nil {
			p.Best = max(p.Best, rep.Score)
		}
		out.Progress[x.ScenarioID] = p
	}
	if active != nil {
		if out.Session, err = s.active(active); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil {
		j := *s.job
		j.Messages = append([]string{}, j.Messages...)
		out.Job = &j
	}
	switch p := s.currentPlan(); {
	case p == nil:
	case p.service != nil:
		b := p.service
		out.ServicePlan = &servicePlanView{ID: p.id, Backend: b.Backend, Location: b.Location, Subscription: b.Subscription.Name, Update: b.AlreadyExists, Budget: b.BudgetEUR, Emails: b.BudgetEmails, Estimate: b.MonthlyCost}
	default:
		out.Plan = viewPlan(p)
	}
	return out, nil
}

func viewPlan(p *plan) *planView {
	l := p.launch
	v := &planView{
		ID: p.id, Scenario: l.Scenario.Metadata.ID, Backend: l.Backend, Minutes: int(l.TTL.Minutes()), KubernetesVersion: l.KubernetesVersion,
		Subscription: l.Subscription.Name, Location: l.Location, Estimate: l.Estimate, MonthSoFarEUR: l.MonthSoFarEUR,
		OverSessionLimit: l.OverSessionLimit, OverMonthlyBudget: l.OverMonthlyBudget, Warnings: []string{},
	}
	for _, f := range l.Findings {
		if f.Severity == engine.Warning {
			v.Warnings = append(v.Warnings, f.Check+": "+f.Detail)
		}
	}
	return v
}

func (s *Server) active(x *session.Session) (*activeView, error) {
	id := x.Identity()
	v := &activeView{
		ID: x.ID, Scenario: x.ScenarioID, Backend: x.Backend, State: x.State, Reason: x.StateReason, ExpiresAt: x.ExpiresAt, Expired: x.Expired(s.now()),
		Estimate: x.EstimatedCostEUR, Groups: []string{id.ResourceGroupName, id.NodeResourceGroupName}, Report: x.LastReport,
		Hints: []string{}, Variables: [][2]string{},
	}
	events, err := s.lab.Events(x.ID)
	if err != nil {
		return nil, err
	}
	v.Events = append([]store.Event{}, events[max(0, len(events)-200):]...)

	var sc *catalog.Scenario
	for _, c := range s.lab.Scenarios() {
		if c.Metadata.ID == x.ScenarioID && c.Hash == x.ScenarioHash {
			sc = c
		}
	}
	if sc == nil || !x.Usable() || v.Expired {
		return v, nil
	}
	v.Usable, v.Private = true, sc.Spec.PrivateCluster
	text, err := sc.Challenge()
	if err != nil {
		return nil, err
	}
	if v.Ticket, err = render(text); err != nil {
		return nil, err
	}
	hints, err := sc.Hints()
	if err != nil {
		return nil, err
	}
	v.HintsTotal = len(hints)
	for _, h := range hints[:min(x.HintsRevealed, len(hints))] {
		html, err := render(h)
		if err != nil {
			return nil, err
		}
		v.Hints = append(v.Hints, html)
	}
	steps, err := sc.Steps()
	if err != nil {
		return nil, err
	}
	v.StepsDone = x.StepsDone()
	for _, step := range steps {
		html := stepView{Title: step.Title}
		if html.Text, err = render(step.Text); err != nil {
			return nil, err
		}
		if html.Commands, err = render(step.Commands); err != nil {
			return nil, err
		}
		v.Steps = append(v.Steps, html)
	}
	// A tutorial has nothing to give away.
	if x.SolutionRevealed || len(steps) > 0 {
		if text, err = sc.Solution(); err != nil {
			return nil, err
		}
		if v.Solution, err = render(text); err != nil {
			return nil, err
		}
	}
	v.Variables, err = s.lab.Variables(x)
	return v, err
}
