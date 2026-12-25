package engine

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	k8s "k8s.io/client-go/kubernetes"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/labtest"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
)

func (r *rig) get(t *testing.T, id string) *catalog.Scenario {
	t.Helper()
	sc, err := r.Catalog.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func (r *rig) plan(t *testing.T, id string) *LaunchPlan {
	t.Helper()
	p, err := r.PrepareStart(bg, r.get(t, id), "bicep", 2*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A private cluster is set up and checked without any connection to Kubernetes.
func TestPrivateCluster(t *testing.T) {
	r := newRig(t)
	r.w.private, r.w.vmProbe = true, labtest.Probe("", "000")
	r.ConnectKube = func(kubernetes.Endpoint, kubernetes.TokenFunc) (k8s.Interface, error) {
		t.Error("connected to a private cluster")
		return nil, errors.New("unreachable")
	}
	r.backend.mutate = func(o map[string]any) {
		scope := safety.ResourceGroupID(sub, o["resourceGroupName"].(string))
		o["resources"] = map[string]any{
			"vnet":           map[string]any{"resourceId": scope + "/providers/Microsoft.Network/virtualNetworks/a", "name": "a"},
			"managementVnet": map[string]any{"resourceId": scope + "/providers/Microsoft.Network/virtualNetworks/m", "name": "m"},
			"managementVm":   map[string]any{"resourceId": scope + "/providers/Microsoft.Compute/virtualMachines/m", "name": "m", "privateIp": "10.30.0.4"},
		}
	}
	s, err := r.Start(bg, r.plan(t, "aks-008"))
	if err != nil || s.State != session.Ready || !slices.Contains(r.w.order, "probe from VM") {
		t.Fatalf("%v %s %v", err, s.State, r.w.order)
	}
	rep, err := r.Check(bg, s)
	if err != nil || rep.Complete || rep.Checks[0].State != "FAIL" {
		t.Fatalf("%+v %v", rep, err)
	}
}

// A backend that exposes a private API server, or the reverse, is not accepted.
func TestExposureMustMatchTheScenario(t *testing.T) {
	for id, private := range map[string]bool{"aks-008": false, "aks-001": true} {
		r := newRig(t)
		r.w.private = private
		s, err := r.Start(bg, r.plan(t, id))
		if err == nil || !strings.Contains(err.Error(), "not exposed as the scenario describes") || s.State != session.Destroyed {
			t.Errorf("%s: %v %s", id, err, s.State)
		}
	}
}

func TestDeletedVaultIsPurged(t *testing.T) {
	for _, purgeErr := range []error{nil, &azure.Error{Status: 403, Code: "AuthorizationFailed"}} {
		r := newRig(t)
		r.w.purgeErr, r.backend.applyErr = purgeErr, errors.New("QuotaExceeded")
		s, err := r.Start(bg, r.plan(t, "aks-004"))
		if err == nil || s.State != session.Destroyed {
			t.Fatalf("%v %s", err, s.State)
		}
		if last := r.w.order[len(r.w.order)-1]; last != "purge kv- of session group" {
			t.Errorf("order %v", r.w.order)
		}
		if told := strings.Contains(strings.Join(r.said, "\n"), "could not be purged"); told != (purgeErr != nil) {
			t.Errorf("reported: %v", told)
		}
	}
	r := newRig(t) // a scenario without a vault asks nothing
	if err := r.Destroy(bg, r.start(t), time.Minute); err != nil || slices.ContainsFunc(r.w.order, func(o string) bool { return strings.HasPrefix(o, "purge") }) {
		t.Errorf("%v %v", err, r.w.order)
	}
}

func TestVersionAndQuotaFollowTheScenario(t *testing.T) {
	r := newRig(t)
	if v := r.plan(t, "aks-007").KubernetesVersion; v != "1.33" {
		t.Errorf("upgrade scenario starts at %s", v)
	}
	if v := r.plan(t, "aks-002").KubernetesVersion; v != "1.34" {
		t.Errorf("other scenarios start at %s", v)
	}
	// One node of 4 vCPUs and two of 2 vCPUs that the learner adds.
	r.w.quota = 8
	r.plan(t, "aks-003")
	r.w.quota = 7
	if _, err := r.PrepareStart(bg, r.get(t, "aks-003"), "bicep", 2*time.Hour); !errors.Is(err, ErrPreflight) {
		t.Errorf("got %v", err)
	}
}

func TestFirewallScenariosNeedPermission(t *testing.T) {
	for _, id := range []string{"aks-009", "aks-010"} {
		r := newRig(t)
		if _, err := r.PrepareStart(bg, r.get(t, id), "bicep", 2*time.Hour); !errors.Is(err, safety.ErrPolicy) {
			t.Errorf("%s: %v", id, err)
		}
		r.Config.Safety.AllowExpensiveProfiles = true
		r.plan(t, id)
	}
}

// In a tutorial the learner builds the cluster. AKSLab starts without one, uses it as
// soon as it exists and removes everything afterwards.
func TestLearnerBuildsTheCluster(t *testing.T) {
	r := newRig(t)
	r.w.unbuilt = true
	p, err := r.PrepareStart(bg, r.get(t, "aks-014"), catalog.Manual, 3*time.Hour)
	if err != nil || p.Estimate.Total <= 0 {
		t.Fatalf("%v %+v", err, p)
	}
	s, err := r.Start(bg, p)
	if err != nil || s.State != session.Ready || r.record(t, s.ID).Phase != registry.Active {
		t.Fatalf("%v %s", err, s.State)
	}
	if want := []string{"create session group", "authorize janitor on session group"}; !slices.Equal(r.w.order, want) {
		t.Fatalf("order %v", r.w.order)
	}
	rep, err := r.Check(bg, s)
	if err != nil || rep.Score != 0 || rep.Checks[0].State != "FAIL" || rep.Checks[2].State != "SKIPPED" || s.StepsDone() != 0 {
		t.Fatalf("%v %+v", err, rep)
	}

	r.w.unbuilt = false
	id := s.Identity()
	r.w.groups[id.NodeResourceGroupName] = &azure.ResourceGroup{ID: "nodes", Name: id.NodeResourceGroupName, ManagedBy: s.Outputs.AKS.ResourceID}
	for range 2 {
		if _, err := r.Check(bg, s); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"create session group", "authorize janitor on session group", "authorize janitor on node group"}; !slices.Equal(r.w.order, want) {
		t.Fatalf("order %v", r.w.order)
	}
	if err := r.Destroy(bg, s, time.Minute); err != nil || len(r.w.groups) != 0 || r.backend.destroys != 0 {
		t.Fatalf("%v %v", err, r.w.groups)
	}
}

// A node group with a name that AKSLab did not choose is never deleted by it, but
// it does count as something that remains.
func TestOtherNodeGroupKeepsCleanupPending(t *testing.T) {
	r := newRig(t)
	r.w.unbuilt = true
	p, err := r.PrepareStart(bg, r.get(t, "aks-014"), catalog.Manual, 3*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Start(bg, p)
	if err != nil {
		t.Fatal(err)
	}
	r.w.groups["MC_x"] = &azure.ResourceGroup{ID: "/groups/MC_x", Name: "MC_x", ManagedBy: s.Outputs.AKS.ResourceID}
	r.w.groups["other"] = &azure.ResourceGroup{ID: "/groups/other", Name: "other"}
	err = r.Destroy(bg, s, 100*time.Millisecond)
	if !errors.Is(err, ErrCleanupPending) || !strings.Contains(err.Error(), "MC_x") || strings.Contains(err.Error(), "other") || s.State != session.CleanupPending {
		t.Fatalf("%v %s", err, s.State)
	}
	delete(r.w.groups, "MC_x") // AKS finishes
	if err := r.Destroy(bg, s, time.Minute); err != nil || r.w.groups["other"] == nil {
		t.Fatal(err)
	}
}
