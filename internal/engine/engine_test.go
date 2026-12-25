package engine

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/fault"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
)

var bg = context.Background()

func (r *rig) prepare(t *testing.T) *LaunchPlan {
	t.Helper()
	p, err := r.PrepareStart(bg, r.scenario(t), "terraform", 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (r *rig) start(t *testing.T) *session.Session {
	t.Helper()
	s, err := r.Start(bg, r.prepare(t))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (r *rig) record(t *testing.T, id string) *registry.Record {
	t.Helper()
	rec, err := r.reg.Get(bg, id)
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestFullLifecycle(t *testing.T) {
	r := newRig(t)
	s := r.start(t)
	if s.State != session.Ready || r.record(t, s.ID).Phase != registry.Active || !r.record(t, s.ID).ExpiresAt.Equal(s.ExpiresAt) {
		t.Fatalf("%+v", s)
	}
	// The janitor must be authorized before anything billable is deployed.
	want := []string{"create session group", "authorize janitor on session group", "plan", "apply", "authorize janitor on node group", "import image"}
	if !slices.Equal(r.w.order, want) {
		t.Fatalf("order %v", r.w.order)
	}
	if info, err := os.Stat(r.Store.KubeconfigPath(s.ID)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("kubeconfig: %v", err)
	}

	rep, err := r.Check(bg, s)
	if err != nil || rep.Complete || rep.Score == 100 || s.State != session.Ready {
		t.Fatalf("before repair: %+v %v %s", rep, err, s.State)
	}
	if text, n, total, err := r.Hint(s); err != nil || n != 1 || total != 3 || text == "" {
		t.Fatalf("%d %d %v", n, total, err)
	}

	r.w.grants = []azure.Grant{{RoleName: "AcrPull", Scope: s.Outputs.Resources["acr"].ResourceID, Permissions: []azure.Permissions{{Actions: []string{"Microsoft.ContainerRegistry/registries/pull/read"}}}}}
	dep, _ := r.kube.AppsV1().Deployments("akslab-app").Get(bg, "inventory-api", getOpts)
	dep.Status.ReadyReplicas, dep.Status.UpdatedReplicas = 2, 2
	if _, err := r.kube.AppsV1().Deployments("akslab-app").UpdateStatus(bg, dep, updOpts); err != nil {
		t.Fatal(err)
	}
	for range 2 { // repeating a check is safe
		if rep, err = r.Check(bg, s); err != nil || !rep.Complete || rep.Score != 100 || s.State != session.Completed {
			t.Fatalf("after repair: %+v %v", rep, err)
		}
	}

	if err := r.Destroy(bg, s, time.Minute); err != nil {
		t.Fatal(err)
	}
	if s.State != session.Destroyed || r.record(t, s.ID).Phase != registry.Destroyed || len(r.w.groups) != 0 || r.backend.destroys != 1 {
		t.Fatalf("%s %v", s.State, r.w.groups)
	}
	if _, err := os.Stat(r.Store.KubeconfigPath(s.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("kubeconfig was kept")
	}
}

func TestPreflightBlocksBeforeAnyWrite(t *testing.T) {
	for name, change := range map[string]func(*rig){
		"no janitor":          func(r *rig) { r.Registry = nil },
		"never reported":      func(r *rig) { r.reg.Beat = nil },
		"stale heartbeat":     func(r *rig) { r.reg.Beat.LastSweepAt = r.clock.Add(-3 * time.Hour) },
		"no dry run":          func(r *rig) { r.reg.Beat.LastDryRunAt = time.Time{} },
		"old runbook":         func(r *rig) { r.reg.Beat.RunbookVersion = "old" },
		"failing janitor":     func(r *rig) { r.reg.Beat.Failures = 1 },
		"no quota":            func(r *rig) { r.w.quota = 7 },
		"missing permissions": func(r *rig) { r.w.missing = []string{"Microsoft.Authorization/roleAssignments/write"} },
		"provider":            func(r *rig) { r.w.providerState = "NotRegistered" },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			change(r)
			if _, err := r.PrepareStart(bg, r.scenario(t), "bicep", 2*time.Hour); !errors.Is(err, ErrPreflight) {
				t.Fatalf("got %v", err)
			}
			if len(r.w.order) != 0 {
				t.Fatalf("writes: %v", r.w.order)
			}
		})
	}
}

func TestCostLimits(t *testing.T) {
	r := newRig(t)
	r.Prices = flatPrices{1}
	if p := r.prepare(t); !p.OverSessionLimit {
		t.Fatalf("estimate %.2f not flagged", p.Estimate.Total)
	}
	r.Prices = flatPrices{0}
	if _, err := r.PrepareStart(bg, r.scenario(t), "bicep", 2*time.Hour); err == nil {
		t.Fatal("unpriced mandatory meter accepted")
	}
}

func TestOnlyOneSession(t *testing.T) {
	r := newRig(t)
	p := r.prepare(t)
	s := r.start(t)
	if _, err := r.Start(bg, p); !errors.Is(err, ErrActiveSession) {
		t.Fatalf("got %v", err)
	}
	// Another workstation: no local session, but the cloud registry knows.
	other := newRig(t)
	other.reg, other.Registry = r.reg, r.reg
	if _, err := other.PrepareStart(bg, other.scenario(t), "bicep", 2*time.Hour); !errors.Is(err, ErrActiveSession) || !strings.Contains(err.Error(), s.ID) {
		t.Fatalf("got %v", err)
	}
}

// Both workstations pass the first check; the registry decides.
func TestConcurrentStartWithdraws(t *testing.T) {
	r := newRig(t)
	p := r.prepare(t)
	rival := safety.NewSessionID()
	r.Registry = &racingRegistry{Memory: r.reg, rival: &registry.Record{Identity: safety.Identity{SessionID: rival}, Phase: registry.Registered}}
	s, err := r.Start(bg, p)
	if !errors.Is(err, ErrActiveSession) || s.State != session.Destroyed || len(r.w.order) != 0 {
		t.Fatalf("%v %v", err, r.w.order)
	}
	if r.record(t, s.ID).Phase != registry.Destroyed {
		t.Fatal("own record not withdrawn")
	}
}

type racingRegistry struct {
	*registry.Memory
	rival *registry.Record
}

func (r *racingRegistry) Insert(ctx context.Context, rec *registry.Record) error {
	_ = r.Memory.Insert(ctx, r.rival)
	return r.Memory.Insert(ctx, rec)
}

func TestFailuresCleanUp(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*rig)
		want   error
	}{
		"plan":  {func(r *rig) { r.backend.planErr = errors.New("unsafe") }, nil},
		"apply": {func(r *rig) { r.backend.applyErr = errors.New("QuotaExceeded") }, nil},
		"foreign output": {func(r *rig) {
			r.backend.mutate = func(o map[string]any) { o["resourceGroupName"] = "rg-akslab-zzzzzzzzzz" }
		}, safety.ErrOwnership},
		"wrong kubelet": {func(r *rig) {
			r.backend.mutate = func(o map[string]any) {
				o["aks"].(map[string]any)["kubeletObjectId"] = "00000000-0000-0000-0000-0000000000ff"
			}
		}, nil},
		"credential in output": {func(r *rig) {
			r.backend.mutate = func(o map[string]any) { o["kubeconfig"] = "secret" }
		}, nil},
		"policy enabled admin user": {func(r *rig) { r.w.adminEnabled = true }, nil},
		"inherited pull permission": {func(r *rig) {
			r.w.grants = []azure.Grant{{RoleName: "Reader", Scope: "/subscriptions/" + sub, Permissions: []azure.Permissions{{Actions: []string{"*/read"}}}}}
		}, fault.ErrNotDemonstrated},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			tc.change(r)
			s, err := r.Start(bg, r.prepare(t))
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("got %v", err)
			}
			if s.State != session.Destroyed || len(r.w.groups) != 0 || r.record(t, s.ID).Phase != registry.Destroyed {
				t.Fatalf("not cleaned up: %s, %v", s.State, r.w.groups)
			}
		})
	}
}

func TestCancellationStillCleansUp(t *testing.T) {
	r := newRig(t)
	p := r.prepare(t)
	ctx, cancel := context.WithCancel(bg)
	r.backend.onApply = cancel
	s, err := r.Start(ctx, p)
	if !errors.Is(err, context.Canceled) || s.State != session.Destroyed || len(r.w.groups) != 0 {
		t.Fatalf("%v %s %v", err, s.State, r.w.groups)
	}
}

func TestStuckDeletionIsReportedAndRetried(t *testing.T) {
	r := newRig(t)
	s := r.start(t)
	r.w.stuck = true
	err := r.Destroy(bg, s, 20*time.Millisecond)
	if !errors.Is(err, ErrCleanupPending) || !strings.Contains(err.Error(), safety.ResourceGroupName(s.ID)) || s.State != session.CleanupPending {
		t.Fatalf("%v %s", err, s.State)
	}
	if rec := r.record(t, s.ID); rec.Phase != registry.CleanupPending || rec.LastError == "" {
		t.Fatalf("%+v", rec)
	}
	r.w.stuck = false
	if err := r.Destroy(bg, s, time.Minute); err != nil || s.State != session.Destroyed {
		t.Fatalf("%v %s", err, s.State)
	}
}

func TestLeftoverNodeGroup(t *testing.T) {
	r := newRig(t)
	s := r.start(t)
	r.w.nodeSurvives = true
	if err := r.Destroy(bg, s, time.Minute); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.w.order, "delete node group") || len(r.w.groups) != 0 {
		t.Fatalf("%v %v", r.w.order, r.w.groups)
	}

	r = newRig(t)
	s = r.start(t)
	r.w.nodeSurvives = true
	r.w.groups[safety.NodeResourceGroupName(s.ID)].ManagedBy = "/subscriptions/" + sub + "/resourceGroups/rg-production/providers/Microsoft.ContainerService/managedClusters/x"
	if err := r.Destroy(bg, s, time.Minute); !errors.Is(err, safety.ErrOwnership) || slices.Contains(r.w.order, "delete node group") {
		t.Fatalf("foreign node group: %v %v", err, r.w.order)
	}
}

func TestOwnershipMismatchDeletesNothing(t *testing.T) {
	r := newRig(t)
	s := r.start(t)
	r.w.groups[safety.ResourceGroupName(s.ID)].Tags = map[string]string{safety.TagManaged: "true", safety.TagSession: s.ID, safety.TagNonce: "other"}
	if err := r.Destroy(bg, s, time.Minute); !errors.Is(err, safety.ErrOwnership) {
		t.Fatalf("got %v", err)
	}
	if slices.Contains(r.w.order, "delete session group") || r.backend.destroys != 0 {
		t.Fatal("something was deleted")
	}
}

// The registry alone must be enough when every local file is gone.
func TestCleanupAfterLosingLocalState(t *testing.T) {
	r := newRig(t)
	s := r.start(t)
	fresh := newRig(t)
	fresh.reg, fresh.Registry, fresh.w, fresh.Cloud = r.reg, r.reg, r.w, r.w

	actions, err := fresh.Cleanup(bg, "", false, time.Minute)
	if err != nil || len(actions) != 1 || actions[0].Result != "not expired, kept" || len(r.w.groups) == 0 {
		t.Fatalf("live session touched: %+v %v", actions, err)
	}
	fresh.clock = s.ExpiresAt
	actions, err = fresh.Cleanup(bg, "", true, time.Minute)
	if err != nil || !strings.HasPrefix(actions[0].Result, "would delete") || slices.Contains(r.w.order, "delete session group") {
		t.Fatalf("dry run: %+v %v", actions, err)
	}
	if _, err := fresh.Cleanup(bg, "", false, time.Minute); err != nil {
		t.Fatal(err)
	}
	if len(r.w.groups) != 0 || r.record(t, s.ID).Phase != registry.Destroyed {
		t.Fatalf("%v", r.w.groups)
	}
}

func TestCleanupRefusesTamperedRecords(t *testing.T) {
	r := newRig(t)
	id := safety.NewSessionID()
	r.w.groups["rg-production"] = &azure.ResourceGroup{Name: "rg-production", Tags: map[string]string{safety.TagManaged: "true"}}
	_ = r.reg.Insert(bg, &registry.Record{Identity: safety.Identity{SessionID: id, SubscriptionID: sub, TenantID: tenant, ResourceGroupName: "rg-production", NodeResourceGroupName: "x", Nonce: strings.Repeat("a", 32)}, Phase: registry.Active})
	if _, err := r.Cleanup(bg, "", false, time.Minute); !errors.Is(err, safety.ErrOwnership) {
		t.Fatalf("got %v", err)
	}
	if len(r.w.order) != 0 || r.record(t, id).Phase != registry.Conflict {
		t.Fatalf("%v", r.w.order)
	}
}

func TestReconcileAfterJanitor(t *testing.T) {
	r := newRig(t)
	s := r.start(t)
	rec := r.record(t, s.ID)
	rec.Phase = registry.Destroyed
	_ = r.reg.Update(bg, rec)
	if _, err := r.Reconcile(bg, s); err != nil || s.State != session.Ready {
		t.Fatalf("registry believed although the group exists: %s %v", s.State, err)
	}
	clear(r.w.groups)
	if _, err := r.Reconcile(bg, s); err != nil || s.State != session.Destroyed {
		t.Fatalf("%s %v", s.State, err)
	}
}

func TestExpiredSessionCannotBeUsed(t *testing.T) {
	r := newRig(t)
	s := r.start(t)
	r.clock = s.ExpiresAt
	if _, err := r.Check(bg, s); !errors.Is(err, ErrExpired) {
		t.Fatalf("got %v", err)
	}
	if _, _, _, err := r.Hint(s); !errors.Is(err, ErrExpired) {
		t.Fatalf("got %v", err)
	}
}

func TestBootstrapAndUninstall(t *testing.T) {
	r := newRig(t)
	r.Registry, r.reg.Beat = nil, nil
	r.Config.Bootstrap.JanitorPrincipalID = ""
	p, err := r.PrepareBootstrap(bg, "bicep", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	boot, err := r.Bootstrap(bg, p)
	if err != nil || !boot.Installed() {
		t.Fatalf("%+v %v", boot, err)
	}
	if want := []string{"create control group", "plan", "apply", "publish Sweep", "run DryRun", "run Sweep"}; !slices.Equal(r.w.order, want) {
		t.Fatalf("%v", r.w.order)
	}
	r.Config.Bootstrap = boot
	if f := r.janitorHealth(bg); f.Severity != OK {
		t.Fatalf("%+v", f)
	}
	if _, err := r.PrepareBootstrap(bg, "terraform", 0, nil); err == nil {
		t.Fatal("silent backend switch accepted")
	}

	s := r.start(t)
	if err := r.Uninstall(bg); !errors.Is(err, ErrActiveSession) {
		t.Fatalf("uninstalled under a live session: %v", err)
	}
	if err := r.Destroy(bg, s, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := r.Uninstall(bg); err != nil || len(r.w.groups) != 0 {
		t.Fatalf("%v %v", err, r.w.groups)
	}
}

func TestBootstrapNeverAdoptsAForeignGroup(t *testing.T) {
	r := newRig(t)
	r.w.groups[safety.ControlResourceGroup] = &azure.ResourceGroup{Name: safety.ControlResourceGroup}
	p, err := r.PrepareBootstrap(bg, "bicep", 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Bootstrap(bg, p); !errors.Is(err, safety.ErrOwnership) || len(r.w.order) != 0 {
		t.Fatalf("%v %v", err, r.w.order)
	}
}
