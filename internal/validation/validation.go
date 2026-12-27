// Package validation runs a scenario's typed checks against actual Azure and
// Kubernetes state and produces the versioned report.
package validation

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	k8s "k8s.io/client-go/kubernetes"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
)

// State is a check outcome. FAIL is an observed wrong state; ERROR means the state
// could not be determined. Neither satisfies a required check.
type State string

// Check outcomes.
const (
	Pass    State = "PASS"
	Fail    State = "FAIL"
	Error   State = "ERROR"
	Skipped State = "SKIPPED"
)

// Result is the outcome of one check.
type Result struct {
	ID            string    `json:"id"`
	Title         string    `json:"title"`
	State         State     `json:"state"`
	Required      bool      `json:"required"`
	Points        int       `json:"points"`
	MaxPoints     int       `json:"maxPoints"`
	Feedback      string    `json:"feedback"`
	Evidence      []string  `json:"evidence,omitempty"`
	ErrorCategory string    `json:"errorCategory,omitempty"`
	StartedAt     time.Time `json:"startedAt"`
	FinishedAt    time.Time `json:"finishedAt"`
}

// Report is the versioned validation report.
type Report struct {
	SchemaVersion   int       `json:"schemaVersion"`
	SessionID       string    `json:"sessionId"`
	ScenarioID      string    `json:"scenarioId"`
	ScenarioVersion string    `json:"scenarioVersion"`
	StartedAt       time.Time `json:"startedAt"`
	FinishedAt      time.Time `json:"finishedAt"`
	Score           int       `json:"score"`
	MaxScore        int       `json:"maxScore"`
	Complete        bool      `json:"complete"`
	Checks          []Result  `json:"checks"`
}

// AzureReader is the read-only Azure access checks need.
type AzureReader interface {
	GetRegistry(ctx context.Context, id string) (*azure.Registry, error)
	ListRegistryTokens(ctx context.Context, id string) ([]string, error)
	EffectiveGrants(ctx context.Context, scope, principalID string) (grants []azure.Grant, complete bool, err error)
	azure.Reader
	azure.ScriptRunner
}

// Target is the verified session a check may look at.
type Target struct {
	Scenario *catalog.Scenario
	Outputs  session.Outputs
	Azure    AzureReader
	Kube     k8s.Interface // nil for a private cluster
	Location string
	// KubernetesVersion is the version the session started with.
	KubernetesVersion string
	// NodeVMSize and AuthorizedIPRanges are what a learner who builds the cluster
	// was asked to use.
	NodeVMSize         string
	AuthorizedIPRanges []string
}

// verdict is what a check function concludes.
type verdict struct {
	state    State
	feedback string
	evidence []string
}

type checkFunc func(ctx context.Context, t Target, p catalog.Params) (verdict, error)

// checks maps the types in schemas/scenario-v1.schema.json to implementations.
var checks = map[string]checkFunc{
	"azure.acr.pullRole":             pullRole,
	"azure.acr.secureAuthentication": secureAuthentication,
	"kubernetes.deploymentReady":     deploymentReady,
	"kubernetes.imagePullProbe":      imagePullProbe,

	"kubernetes.workloadReady":    workloadReady,
	"kubernetes.placement":        placement,
	"kubernetes.volumeBound":      volumeBound,
	"kubernetes.volumeTopology":   volumeTopology,
	"kubernetes.noStoredSecrets":  noStoredSecrets,
	"kubernetes.disruptionBudget": disruptionBudget,

	"kubernetes.sharedVolume":   sharedVolume,
	"kubernetes.volumeRetained": volumeRetained,
	"kubernetes.sourceRanges":   sourceRanges,
	"kubernetes.access":         clusterAccess,
	"kubernetes.deployed":       deployed,
	"kubernetes.reachable":      reachable,

	"kubernetes.unchanged":         unchanged,
	"kubernetes.serviceReaches":    serviceReaches,
	"kubernetes.memoryLimit":       memoryLimit,
	"kubernetes.volumeKept":        volumeKept,
	"kubernetes.networkPolicy":     networkPolicy,
	"kubernetes.autoscaler":        autoscaler,
	"kubernetes.permissions":       permissions,
	"kubernetes.livenessProbe":     livenessProbe,
	"kubernetes.webhooks":          webhooks,
	"kubernetes.cronJob":           cronJob,
	"kubernetes.cronJobRan":        cronJobRan,
	"kubernetes.namespaceQuota":    namespaceQuota,
	"kubernetes.namespaceDefaults": namespaceDefaults,
	"kubernetes.podSecurity":       podSecurity,
	"kubernetes.volumeCopy":        volumeCopy,
	"kubernetes.secretVolume":      secretVolume,
	"kubernetes.zoneSpread":        zoneSpread,

	"azure.gitops.extension":       gitopsExtension,
	"azure.gitops.configuration":   gitopsConfiguration,
	"kubernetes.managedByGit":      managedByGit,
	"azure.aks.serviceMesh":        serviceMesh,
	"kubernetes.inMesh":            inMesh,
	"kubernetes.strictTLS":         strictTLS,
	"kubernetes.trafficSplit":      trafficSplit,
	"kubernetes.meshAuthorization": meshAuthorization,
	"azure.aks.advancedNetworking": advancedNetworking,
	"kubernetes.closedByDefault":   closedByDefault,
	"kubernetes.httpPolicy":        httpPolicy,
	"kubernetes.namePolicy":        namePolicy,
	"azure.monitor.workspace":      monitorWorkspace,
	"azure.monitor.grafana":        grafanaReady,
	"azure.aks.managedPrometheus":  managedPrometheus,
	"kubernetes.monitored":         monitored,
	"azure.monitor.alertRule":      alertRule,
	"azure.ai.model":               modelReady,
	"azure.ai.identity":            modelIdentity,
	"kubernetes.jobResult":         jobResult,
	"kubernetes.deploymentSetting": deploymentSetting,
	"kubernetes.readsOnly":         readsOnly,

	"azure.network.securityRules":   securityRules,
	"azure.network.internalAddress": internalAddress,
	"azure.disk.snapshot":           diskSnapshot,

	"azure.aks.nodePool":           nodePool,
	"azure.aks.upgradeChannels":    upgradeChannels,
	"azure.aks.maintenanceWindow":  maintenanceWindow,
	"azure.network.publicAddress":  publicAddress,
	"azure.network.subnet":         subnetReady,
	"azure.identity.networkAccess": networkIdentity,
	"azure.aks.asOrdered":          clusterAsOrdered,
	"azure.aks.systemPoolReserved": systemPoolReserved,
	"azure.aks.subnetHeadroom":     subnetHeadroom,
	"azure.aks.healthy":            clusterHealthy,
	"azure.aks.upgraded":           upgraded,
	"azure.aks.private":            stillPrivate,

	"azure.identity.federation":      federation,
	"azure.keyvault.leastPrivilege":  vaultLeastPrivilege,
	"azure.aks.namespaceAccess":      namespaceAccess,
	"azure.aks.entraOnly":            entraOnly,
	"azure.vm.reachesApi":            vmReachesAPI,
	"azure.dns.linked":               dnsLinked,
	"azure.firewall.applicationRule": applicationRule,
	"azure.firewall.networkRule":     networkRule,
	"azure.aks.egressPath":           egressPath,
	"azure.network.transit":          transit,
}

// Run executes every check in order. It never repairs anything.
func Run(ctx context.Context, t Target) Report {
	rep := Report{SchemaVersion: 1, SessionID: t.Outputs.SessionID, ScenarioID: t.Scenario.Metadata.ID, ScenarioVersion: t.Scenario.Metadata.Version, StartedAt: time.Now().UTC(), Complete: true}
	states := map[string]State{}
	for _, c := range t.Scenario.Spec.Validation.Checks {
		r := runOne(ctx, t, c, states)
		states[c.ID] = r.State
		rep.Checks = append(rep.Checks, r)
		rep.Score += r.Points
		rep.MaxScore += r.MaxPoints
		if r.Required && r.State != Pass {
			rep.Complete = false
		}
	}
	rep.FinishedAt = time.Now().UTC()
	return rep
}

func runOne(ctx context.Context, t Target, c catalog.Check, states map[string]State) Result {
	r := Result{ID: c.ID, Title: c.Title, Required: c.Required, MaxPoints: c.Points, StartedAt: time.Now().UTC()}
	defer func() { r.FinishedAt = time.Now().UTC() }()
	for _, dep := range c.DependsOn {
		if states[dep] != Pass {
			r.State, r.ErrorCategory = Skipped, "dependency"
			r.Feedback = fmt.Sprintf("Not evaluated because %s did not pass.", dep)
			r.FinishedAt = time.Now().UTC()
			return r
		}
	}
	fn, ok := checks[c.Type]
	var v verdict
	err := fmt.Errorf("no implementation for check type %q", c.Type)
	switch {
	case ok && t.Kube == nil && strings.HasPrefix(c.Type, "kubernetes."):
		err = errors.New("there is no connection to the cluster")
	case ok:
		v, err = fn(ctx, t, c.Params)
	}
	if err != nil {
		r.State, r.ErrorCategory = Error, categorize(err)
		r.Feedback = "The state could not be determined; this is not a verdict on your solution. Run the check again."
		r.Evidence = []string{safety.Redact(err.Error())}
	} else {
		r.State, r.Feedback = v.state, v.feedback
		for _, e := range v.evidence {
			r.Evidence = append(r.Evidence, safety.Redact(e))
		}
	}
	if r.State == Pass {
		r.Points = c.Points
	}
	r.FinishedAt = time.Now().UTC()
	return r
}

func categorize(err error) string {
	var netErr net.Error
	switch {
	case azure.IsStatus(err, http.StatusUnauthorized, http.StatusForbidden), apierrors.IsForbidden(err), apierrors.IsUnauthorized(err):
		return "authorization"
	case errors.Is(err, context.DeadlineExceeded), apierrors.IsTimeout(err), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &netErr):
		return "unreachable"
	}
	return "internal"
}

func pass(feedback string, evidence ...string) (verdict, error) {
	return verdict{Pass, feedback, evidence}, nil
}

func fail(feedback string, evidence ...string) (verdict, error) {
	return verdict{Fail, feedback, evidence}, nil
}

func (t Target) imageRef(p catalog.Params) (ref, digest string, err error) {
	reg, err := t.Outputs.Resource(p.Registry)
	if err != nil {
		return "", "", err
	}
	img, ok := t.Scenario.Image(p.Image)
	if !ok {
		return "", "", fmt.Errorf("unknown image %q", p.Image)
	}
	return img.PrivateRef(reg.LoginServer), img.Digest(), nil
}

func describeGrant(g azure.Grant) string {
	return fmt.Sprintf("role %q at scope %s", g.RoleName, g.Scope)
}

// registryActions are permissions that matter for judging a registry grant.
var registryActions = []string{
	"Microsoft.ContainerRegistry/registries/pull/read",
	"Microsoft.ContainerRegistry/registries/push/write",
	"Microsoft.ContainerRegistry/registries/write",
	"Microsoft.ContainerRegistry/registries/delete",
	"Microsoft.ContainerRegistry/registries/artifacts/delete",
	"Microsoft.ContainerRegistry/registries/listCredentials/action",
	"Microsoft.Authorization/roleAssignments/write",
}

// splitGrants separates a least-privilege registry grant from excessive ones.
// Grants without any registry permission are ignored.
func splitGrants(grants []azure.Grant, registryID string) (narrow, excessive []azure.Grant) {
	for _, g := range grants {
		relevant := false
		for _, a := range registryActions {
			relevant = relevant || g.Allows(a)
		}
		switch {
		case !relevant:
		case strings.EqualFold(g.Scope, registryID) && g.PullOnly():
			narrow = append(narrow, g)
		default:
			excessive = append(excessive, g)
		}
	}
	return narrow, excessive
}

func describe(grants []azure.Grant, complete bool) []string {
	var out []string
	for _, g := range grants {
		out = append(out, describeGrant(g))
	}
	if !complete {
		out = append(out, "group memberships of the identity could not be inspected")
	}
	return out
}
