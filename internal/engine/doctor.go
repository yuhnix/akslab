package engine

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/registry"
	"github.com/yuhnix/akslab/internal/safety"
)

// Finding severities.
const (
	OK      = "OK"
	Warning = "WARNING"
	Blocker = "BLOCKER"
)

// Finding is one preflight observation.
type Finding struct {
	Check    string `json:"check"`
	Severity string `json:"severity"`
	Detail   string `json:"detail"`
	Remedy   string `json:"remedy,omitempty"`
}

// requiredActions are the control-plane permissions a session needs.
var requiredActions = []string{
	"Microsoft.Resources/subscriptions/resourceGroups/write",
	"Microsoft.Resources/subscriptions/resourceGroups/delete",
	"Microsoft.Resources/deployments/write",
	"Microsoft.Resources/deployments/whatIf/action",
	"Microsoft.Authorization/roleAssignments/write",
	"Microsoft.ContainerService/managedClusters/write",
	"Microsoft.ContainerService/managedClusters/listClusterUserCredential/action",
	"Microsoft.ContainerRegistry/registries/write",
	"Microsoft.ContainerRegistry/registries/importImage/action",
}

// lookPath is replaced in tests.
var lookPath = exec.LookPath

// Doctor checks everything a launch depends on without changing anything.
func (e *Engine) Doctor(ctx context.Context, sc *catalog.Scenario, backends []string) []Finding {
	var out []Finding
	add := func(check, severity, remedy, format string, args ...any) {
		out = append(out, Finding{Check: check, Severity: severity, Detail: fmt.Sprintf(format, args...), Remedy: remedy})
	}

	for tool, remedy := range map[string]string{"az": "install the Azure CLI", "kubectl": "run `az aks install-cli`", "kubelogin": "run `az aks install-cli`"} {
		if path, err := lookPath(tool); err != nil {
			add("tool "+tool, Blocker, remedy, "%s was not found in PATH", tool)
		} else {
			add("tool "+tool, OK, "", "%s", path)
		}
	}
	slices.SortFunc(out, func(a, b Finding) int { return strings.Compare(a.Check, b.Check) })
	for _, b := range backends {
		if b == catalog.Manual {
			continue // needs only the tools above
		}
		if err := e.Provisioners[b].Preflight(ctx); err != nil {
			add("backend "+b, Blocker, "", "%v", err)
		} else {
			add("backend "+b, OK, "", "ready")
		}
	}

	who, err := e.Cloud.Whoami(ctx)
	if err != nil {
		add("identity", Blocker, "az login --tenant "+e.Config.Safety.TenantID, "%v", err)
		return out // nothing below can work
	}
	add("identity", OK, "", "%s %s", who.Type, who.ObjectID)

	sub, err := e.Cloud.GetSubscription(ctx)
	switch {
	case err != nil:
		add("subscription", Blocker, "", "%v", err)
		return out
	case sub.State != "Enabled":
		add("subscription", Blocker, "", "%s is %s", sub.Name, sub.State)
	default:
		add("subscription", OK, "", "%s (%s)", sub.Name, sub.ID)
	}

	if missing, err := e.Cloud.MissingActions(ctx, requiredActions); err != nil {
		add("permissions", Blocker, "", "cannot read your permissions: %v", err)
	} else if len(missing) > 0 {
		add("permissions", Blocker, "you need Owner, or Contributor plus Role Based Access Control Administrator, on the lab subscription", "missing: %s", strings.Join(missing, ", "))
	} else {
		add("permissions", OK, "", "sufficient at subscription scope")
	}

	for _, ns := range sc.Spec.Prerequisites.Providers {
		state, err := e.Cloud.ProviderState(ctx, ns)
		if err != nil {
			add("provider "+ns, Blocker, "", "%v", err)
		} else if state != "Registered" {
			add("provider "+ns, Blocker, "az provider register --subscription "+e.Config.Safety.SubscriptionID+" --namespace "+ns, "%s", state)
		} else {
			add("provider "+ns, OK, "", "registered")
		}
	}

	e.checkCompute(ctx, sc, add)

	if on, err := e.Cloud.DefenderForContainers(ctx); err == nil && on {
		add("paid plans", Warning, "", "Microsoft Defender for Containers is on for this subscription and bills lab clusters too; that cost is not in the estimate")
	}
	if len(e.Config.Safety.AuthorizedIPRanges) == 0 {
		add("API exposure", Warning, "set safety.authorizedIpRanges in the configuration, for example [\"203.0.113.7/32\"]", "the Kubernetes API endpoint will be reachable from any address; it accepts Entra sign-in only")
	}
	out = append(out, e.janitorHealth(ctx))
	return out
}

func (e *Engine) checkCompute(ctx context.Context, sc *catalog.Scenario, add func(check, severity, remedy, format string, args ...any)) {
	loc, vm := e.Config.Location, e.vmSize(sc)
	sku, err := e.Cloud.VMSku(ctx, loc, vm)
	if err != nil {
		add("VM size", Blocker, "", "%v", err)
		return
	}
	if len(sku.Restrictions) > 0 {
		add("VM size", Blocker, "request access through Azure support or enroll another approved region", "%s is restricted in %s: %s", vm, loc, strings.Join(sku.Restrictions, ", "))
		return
	}
	add("VM size", OK, "", "%s is available in %s", vm, loc)

	need := sku.VCPUs * sc.Spec.Prerequisites.MinimumSystemNodes
	if extra := sc.Spec.Prerequisites.AdditionalNodes; extra > 0 {
		name := safety.SmallSize(vm)
		small, err := e.Cloud.VMSku(ctx, loc, name)
		if err != nil {
			add("small VM size", Blocker, "", "%v", err)
			return
		}
		if len(small.Restrictions) > 0 {
			add("small VM size", Blocker, "request access through Azure support or enroll another approved region", "%s is restricted in %s: %s", name, loc, strings.Join(small.Restrictions, ", "))
			return
		}
		add("small VM size", OK, "", "%s is available in %s", name, loc)
		need += small.VCPUs * extra
	}
	family, total, err := e.Cloud.ComputeQuota(ctx, loc, sku.Family)
	switch {
	case err != nil:
		add("quota", Blocker, "", "%v", err)
	case need == 0 || family.Free() < need || total.Free() < need:
		add("quota", Blocker, "request a quota increase in the Azure Portal under Quotas", "%d vCPUs needed; free: %d in %s, %d in the region", need, family.Free(), family.Name, total.Free())
	default:
		add("quota", OK, "", "%d vCPUs needed; free: %d in %s, %d in the region", need, family.Free(), family.Name, total.Free())
	}
}

// vmSize picks the first size both the user and the scenario approve.
func (e *Engine) vmSize(sc *catalog.Scenario) string {
	for _, s := range sc.Spec.Prerequisites.ApprovedNodeSkus {
		if safety.SizeApproved(e.Config.Safety.AllowedVMSkus, s) {
			return s
		}
	}
	return sc.Spec.Prerequisites.ApprovedNodeSkus[0] // the policy check reports it
}

// janitorHealth blocks launches unless independent cleanup demonstrably works.
func (e *Engine) janitorHealth(ctx context.Context) Finding {
	f := Finding{Check: "expiry service", Severity: Blocker, Remedy: "akslab bootstrap"}
	if e.Registry == nil {
		f.Detail = "not installed"
		return f
	}
	beat, err := e.Registry.Heartbeat(ctx)
	if errors.Is(err, registry.ErrNotFound) {
		f.Detail = "has never reported"
		return f
	}
	if err != nil {
		f.Detail, f.Remedy = err.Error(), ""
		return f
	}
	_, want, err := Runbook(e.Assets)
	limit := time.Duration(e.Config.Safety.JanitorMaxHeartbeatHours * float64(time.Hour))
	age := e.now().Sub(beat.LastSweepAt)
	switch {
	case err != nil:
		f.Detail = err.Error()
	case beat.LastDryRunAt.IsZero() || beat.LastSweepAt.IsZero():
		f.Detail = "has not completed its first dry run and sweep"
	case beat.RunbookVersion != want:
		f.Detail = fmt.Sprintf("runs runbook %s, this release needs %s", beat.RunbookVersion, want)
	case age > limit:
		f.Detail = fmt.Sprintf("last sweep was %s ago, the limit is %s", age.Round(time.Minute), limit)
		f.Remedy = "check the jobs of the Automation account in " + safety.ControlResourceGroup
	case beat.Failures > 0:
		f.Detail = fmt.Sprintf("reported %d failed cleanups in its last sweep", beat.Failures)
		f.Remedy = "akslab cleanup --dry-run"
	default:
		return Finding{Check: f.Check, Severity: OK, Detail: fmt.Sprintf("last sweep %s ago", age.Round(time.Minute))}
	}
	return f
}

// Blockers returns an error describing every blocking finding.
func Blockers(findings []Finding) error {
	var errs []error
	for _, f := range findings {
		if f.Severity != Blocker {
			continue
		}
		msg := f.Check + ": " + f.Detail
		if f.Remedy != "" {
			msg += " (" + f.Remedy + ")"
		}
		errs = append(errs, fmt.Errorf("%w: %s", ErrPreflight, msg))
	}
	return errors.Join(errs...)
}
