package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
	"github.com/yuhnix/akslab/internal/store"
)

// DefaultCleanupWait bounds how long a command waits for Azure to finish.
const DefaultCleanupWait = 45 * time.Minute

// Destroy removes a session and verifies that nothing remains.
func (e *Engine) Destroy(ctx context.Context, s *session.Session, wait time.Duration) error {
	unlock, err := e.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	fresh, err := e.Store.Get(s.ID)
	if err != nil {
		return err
	}
	*s = *fresh
	return e.destroyLocked(ctx, s, wait)
}

func (e *Engine) destroyLocked(ctx context.Context, s *session.Session, wait time.Duration) error {
	if s.Terminal() {
		return nil
	}
	if err := e.move(s, session.Destroying, s.StateReason); err != nil {
		return err
	}
	e.step(s, "Destroying session %s", s.ID)
	if err := e.updateRegistry(ctx, s.ID, func(r *registry.Record) { r.Phase = registry.Destroying }); err != nil {
		// Local identity plus Azure tags still prove ownership.
		e.step(s, "The cloud registry could not be updated: %v", err)
	}
	err := e.remove(ctx, s.Identity(), wait, func(ctx context.Context) error { return e.nativeDestroy(ctx, s) })
	if err != nil {
		reason := safety.Redact(err.Error())
		_ = e.updateRegistry(context.WithoutCancel(ctx), s.ID, func(r *registry.Record) { r.Phase, r.LastError = registry.CleanupPending, reason })
		return errors.Join(err, e.move(s, session.CleanupPending, reason))
	}
	e.purgeVault(ctx, s.Identity(), s.ScenarioID, s.Location)
	if err := e.updateRegistry(ctx, s.ID, func(r *registry.Record) { r.Phase, r.LastError = registry.Destroyed, "" }); err != nil && !errors.Is(err, registry.ErrNotFound) {
		e.step(s, "The cloud registry could not be updated; the next sweep will do it: %v", err)
	}
	return e.finish(s, "")
}

// finish marks a session destroyed and removes local state that is now stale and
// may be sensitive. Metadata and the operation log are kept.
func (e *Engine) finish(s *session.Session, reason string) error {
	ended := e.now().UTC()
	s.EndedAt = &ended
	if err := e.move(s, session.Destroyed, reason); err != nil {
		return err
	}
	dir, err := e.Store.Dir(s.ID)
	if err != nil {
		return err
	}
	return errors.Join(os.RemoveAll(filepath.Join(dir, "terraform")), os.RemoveAll(filepath.Join(dir, "bicep")), os.RemoveAll(e.Store.KubeconfigPath(s.ID)))
}

// purgeVault removes the soft-deleted key vault that Azure keeps after its group is
// gone. It is free and holds a synthetic secret, so a failure is only reported.
func (e *Engine) purgeVault(ctx context.Context, id safety.Identity, scenarioID, location string) {
	sc, err := e.Catalog.Get(scenarioID)
	if err != nil || !sc.Uses("Microsoft.KeyVault") {
		return
	}
	name := safety.VaultName(id.SessionID)
	if err := e.Cloud.PurgeVault(ctx, location, name, safety.ResourceGroupID(id.SubscriptionID, id.ResourceGroupName)); err != nil {
		e.say("The deleted key vault %s could not be purged; Azure removes it within 7 days at no cost: %v", name, err)
	}
}

func (e *Engine) nativeDestroy(ctx context.Context, s *session.Session) error {
	backend := e.Provisioners[s.Backend]
	sc, err := e.Catalog.Get(s.ScenarioID)
	if err != nil || backend == nil {
		return nil //nolint:nilerr // the resource group is removed regardless
	}
	if s.ScenarioHash != sc.Hash {
		return errors.New("the bundled scenario changed since this session was created")
	}
	who, err := e.Cloud.Whoami(ctx)
	if err != nil {
		return err
	}
	req, err := e.request(s, &LaunchPlan{Scenario: sc, VMSize: s.NodeVMSize, KubernetesVersion: s.KubernetesVersion, Operator: who})
	if err != nil {
		return err
	}
	return backend.Destroy(ctx, req)
}

// remove deletes the resource groups of a verified identity. Native cleanup is an
// optimization: whatever it leaves behind goes with the resource group.
func (e *Engine) remove(ctx context.Context, id safety.Identity, wait time.Duration, native func(context.Context) error) error {
	if err := id.Validate(e.Config.Safety.SubscriptionID, e.Config.Safety.TenantID); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	group, err := e.Cloud.GetResourceGroup(ctx, id.ResourceGroupName)
	switch {
	case errors.Is(err, azure.ErrNotFound):
	case err != nil:
		return fmt.Errorf("%w: cannot inspect %s: %w", ErrCleanupPending, id.ResourceGroupName, err)
	default:
		if err := id.VerifySessionGroup(group.Name, group.Tags); err != nil {
			return err
		}
		if native != nil {
			if err := native(ctx); err != nil {
				e.say("Backend cleanup was incomplete, removing the resource group instead: %v", err)
			}
		}
		if err := e.Cloud.CancelDeployments(ctx, id.ResourceGroupName); err != nil && !errors.Is(err, azure.ErrNotFound) {
			e.say("Running deployments could not be cancelled: %v", err)
		}
		if err := e.Cloud.DeleteResourceGroup(ctx, id.ResourceGroupName); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrCleanupPending, id.ResourceGroupName, err)
		}
		e.say("Waiting for Azure to delete %s", id.ResourceGroupName)
	}
	return e.awaitAbsence(ctx, id)
}

// awaitAbsence returns nil only when ARM confirms that both resource groups, every
// other group of a session cluster and every tagged resource are gone.
func (e *Engine) awaitAbsence(ctx context.Context, id safety.Identity) error {
	var remaining []string
	nodeRequested := false
	for polls := 0; ; polls++ {
		remaining = remaining[:0]
		_, err := e.Cloud.GetResourceGroup(ctx, id.ResourceGroupName)
		sessionGone := errors.Is(err, azure.ErrNotFound)
		if !sessionGone {
			remaining = append(remaining, safety.ResourceGroupID(id.SubscriptionID, id.ResourceGroupName))
		}
		node, err := e.Cloud.GetResourceGroup(ctx, id.NodeResourceGroupName)
		if !errors.Is(err, azure.ErrNotFound) {
			remaining = append(remaining, safety.ResourceGroupID(id.SubscriptionID, id.NodeResourceGroupName))
		}
		// AKS removes its node group itself. Step in only if it is still there well
		// after the session group disappeared, and only with proven ownership.
		if err == nil && sessionGone && !nodeRequested && polls >= 4 {
			if err := id.VerifyNodeGroup(node.Name, node.ManagedBy); err != nil {
				return err
			}
			if err := e.Cloud.DeleteResourceGroup(ctx, node.Name); err != nil {
				return fmt.Errorf("%w: %s: %w", ErrCleanupPending, node.Name, err)
			}
			nodeRequested = true
		}
		if len(remaining) == 0 {
			tagged, err := e.Cloud.ListSessionResources(ctx, id.SessionID)
			// A learner who built the cluster may have chosen another node group name.
			var managed []azure.ResourceGroup
			if err == nil {
				managed, err = azure.ManagedGroups(ctx, e.Cloud, id.SubscriptionID, safety.ResourceGroupID(id.SubscriptionID, id.ResourceGroupName))
			}
			if err == nil && len(tagged)+len(managed) == 0 {
				return nil
			}
			for _, g := range managed {
				remaining = append(remaining, g.ID)
			}
			for _, r := range tagged {
				remaining = append(remaining, r.ID)
			}
			if err != nil {
				remaining = append(remaining, "(inventory unavailable: "+err.Error()+")")
			}
		}
		if err := azure.Wait(ctx, e.poll()); err != nil {
			return fmt.Errorf("%w; still present: %s", ErrCleanupPending, strings.Join(remaining, ", "))
		}
	}
}

// CleanupAction is what cleanup found or did for one registered session.
type CleanupAction struct {
	SessionID     string    `json:"sessionId"`
	ResourceGroup string    `json:"resourceGroup"`
	Phase         string    `json:"phase"`
	ExpiresAt     time.Time `json:"expiresAt"`
	Result        string    `json:"result"`
}

// Cleanup reconciles the cloud registry. Without a session ID it acts only on
// expired sessions and unfinished deletions; it works without local files.
func (e *Engine) Cleanup(ctx context.Context, sessionID string, dryRun bool, wait time.Duration) ([]CleanupAction, error) {
	unlock, err := e.Store.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if e.Registry == nil {
		return nil, errors.New("the session registry is not configured, run `akslab bootstrap`")
	}
	open, err := e.Registry.ListOpen(ctx)
	if err != nil {
		return nil, err
	}
	var actions []CleanupAction
	var errs []error
	for _, r := range open {
		if sessionID != "" && r.SessionID != sessionID {
			continue
		}
		a := CleanupAction{SessionID: r.SessionID, ResourceGroup: r.ResourceGroupName, Phase: string(r.Phase), ExpiresAt: r.ExpiresAt}
		due := sessionID != "" || !e.now().Before(r.ExpiresAt) || r.Phase == registry.Destroying || r.Phase == registry.CleanupPending
		switch {
		case !due:
			a.Result = "not expired, kept"
		case dryRun:
			a.Result = e.previewRemoval(ctx, r)
		default:
			if err := e.removeRegistered(ctx, r, wait); err != nil {
				a.Result = err.Error()
				errs = append(errs, err)
			} else {
				a.Result = "removed and verified"
			}
		}
		actions = append(actions, a)
	}
	if !dryRun {
		errs = append(errs, e.reconcileLocal(ctx, sessionID))
	}
	return actions, errors.Join(errs...)
}

func (e *Engine) previewRemoval(ctx context.Context, r *registry.Record) string {
	if err := r.Validate(e.Config.Safety.SubscriptionID, e.Config.Safety.TenantID); err != nil {
		return "would not delete: " + err.Error()
	}
	g, err := e.Cloud.GetResourceGroup(ctx, r.ResourceGroupName)
	if errors.Is(err, azure.ErrNotFound) {
		return "would verify that nothing remains"
	}
	if err != nil {
		return "cannot inspect: " + err.Error()
	}
	if err := r.VerifySessionGroup(g.Name, g.Tags); err != nil {
		return "would not delete: " + err.Error()
	}
	return "would delete " + r.ResourceGroupName
}

func (e *Engine) removeRegistered(ctx context.Context, r *registry.Record, wait time.Duration) error {
	if s, err := e.Store.Get(r.SessionID); err == nil && !s.Terminal() {
		return e.destroyLocked(ctx, s, wait)
	}
	err := e.remove(ctx, r.Identity, wait, nil)
	phase, reason := registry.Destroyed, ""
	if err != nil {
		phase, reason = registry.CleanupPending, safety.Redact(err.Error())
		if errors.Is(err, safety.ErrOwnership) {
			phase = registry.Conflict
		}
	}
	if err == nil {
		e.purgeVault(ctx, r.Identity, r.ScenarioID, r.Location)
	}
	return errors.Join(err, e.updateRegistry(context.WithoutCancel(ctx), r.SessionID, func(r *registry.Record) { r.Phase, r.LastError = phase, reason }))
}

// reconcileLocal finishes local sessions that the janitor already removed.
func (e *Engine) reconcileLocal(ctx context.Context, sessionID string) error {
	all, err := e.Store.List()
	if err != nil {
		return err
	}
	var errs []error
	for _, s := range all {
		if s.Terminal() || sessionID != "" && s.ID != sessionID {
			continue
		}
		if _, err := e.Reconcile(ctx, s); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Reconcile compares a local session with the cloud. If the registry recorded
// its removal and ARM agrees, the local session is closed.
func (e *Engine) Reconcile(ctx context.Context, s *session.Session) (*registry.Record, error) {
	if e.Registry == nil || s.Terminal() {
		return nil, nil
	}
	rec, err := e.Registry.Get(ctx, s.ID)
	unregistered := errors.Is(err, registry.ErrNotFound)
	if err != nil && !unregistered {
		return nil, err
	}
	if !unregistered && rec.Phase != registry.Destroyed || unregistered && s.State != session.Planned {
		return rec, nil
	}
	for _, name := range []string{safety.ResourceGroupName(s.ID), safety.NodeResourceGroupName(s.ID)} {
		if _, err := e.Cloud.GetResourceGroup(ctx, name); !errors.Is(err, azure.ErrNotFound) {
			return rec, err
		}
	}
	if err := e.move(s, session.Destroying, "removed by the expiry service"); err != nil {
		return rec, err
	}
	return rec, e.finish(s, "removed by the expiry service")
}

// SelectSession returns the requested or the active session.
func (e *Engine) SelectSession(id string) (*session.Session, error) {
	if id != "" {
		return e.Store.Get(id)
	}
	s, err := e.Store.Active()
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("%w; start one with `akslab start`", err)
	}
	return s, err
}
