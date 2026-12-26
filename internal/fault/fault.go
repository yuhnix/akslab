// Package fault runs a scenario's trusted setup operations and proves the intended
// starting state before the exercise begins: a fault, or for a request its absence.
package fault

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8s "k8s.io/client-go/kubernetes"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/manifest"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
)

// ErrNotDemonstrated means the environment does not show the intended fault, so
// the exercise would be misleading.
var ErrNotDemonstrated = errors.New("the intended starting state could not be demonstrated")

// Azure is the access that setup operations need.
type Azure interface {
	EffectiveGrants(ctx context.Context, scope, principalID string) (grants []azure.Grant, complete bool, err error)
	ImportImage(ctx context.Context, registryID, source, repository, tag string) error
	VerifyImage(ctx context.Context, loginServer, repository, digest string) error
	PutVaultSecret(ctx context.Context, vaultID, name, value string) error
	azure.Reader
	azure.ScriptRunner
}

// Target is the verified session being set up.
type Target struct {
	Scenario *catalog.Scenario
	Outputs  session.Outputs
	Azure    Azure
	Kube     k8s.Interface // nil for a private cluster
	Location string
	Report   func(string)
}

type operation func(ctx context.Context, t Target, p catalog.Params) error

// operations maps the types in schemas/scenario-v1.schema.json to code.
var operations = map[string]operation{
	"acr.assertNoPullGrant": assertNoPullGrant,
	"acr.importImage":       importImage,
	"keyvault.putSecret":    putSecret,
	"kubernetes.apply":      apply,
	"kubernetes.restartDNS": restartDNS,
	"expectInitialState":    expectInitialState,
}

// Run executes the setup operations in order and stops at the first problem.
func Run(ctx context.Context, t Target) error {
	for i, op := range t.Scenario.Spec.Setup.Operations {
		fn, ok := operations[op.Type]
		if !ok {
			return fmt.Errorf("no implementation for setup operation %q", op.Type)
		}
		if err := fn(ctx, t, op.Params); err != nil {
			return fmt.Errorf("setup step %d (%s): %w", i+1, op.Type, err)
		}
	}
	return nil
}

// assertNoPullGrant detects inherited permissions that would hide the fault.
func assertNoPullGrant(ctx context.Context, t Target, p catalog.Params) error {
	reg, err := t.Outputs.Resource(p.Registry)
	if err != nil {
		return err
	}
	grants, _, err := t.Azure.EffectiveGrants(ctx, reg.ResourceID, t.Outputs.AKS.KubeletObjectID)
	if err != nil {
		return err
	}
	for _, g := range grants {
		if g.GivesPull() {
			return fmt.Errorf("%w: role %q at %s already applies to the cluster", ErrNotDemonstrated, g.RoleName, g.Scope)
		}
	}
	return nil
}

func importImage(ctx context.Context, t Target, p catalog.Params) error {
	reg, err := t.Outputs.Resource(p.Registry)
	if err != nil {
		return err
	}
	img, ok := t.Scenario.Image(p.Image)
	if !ok {
		return fmt.Errorf("unknown image %q", p.Image)
	}
	t.Report("Importing the application image into the private registry")
	if err := t.Azure.ImportImage(ctx, reg.ResourceID, img.Source, img.Repository, img.Tag); err != nil {
		return err
	}
	return t.Azure.VerifyImage(ctx, reg.LoginServer, img.Repository, img.Digest())
}

// putSecret stores a random value. It exists only in the vault: nothing prints,
// logs or remembers it.
func putSecret(ctx context.Context, t Target, p catalog.Params) error {
	vault, err := t.Outputs.Resource(p.Vault)
	if err != nil {
		return err
	}
	t.Report("Storing a synthetic secret in the key vault")
	return t.Azure.PutVaultSecret(ctx, vault.ResourceID, p.Secret, rand.Text())
}

func apply(ctx context.Context, t Target, p catalog.Params) error {
	raw, err := manifest.Render(t.Scenario, t.Outputs, t.Location, p.Manifest, p.Registry)
	if err != nil {
		return err
	}
	t.Report("Deploying the workload")
	return kubernetes.Apply(ctx, t.Kube, raw, t.Scenario.Spec.Workload.Namespace)
}

// restartDNS makes the cluster's DNS service read the settings that were just applied.
func restartDNS(ctx context.Context, t Target, _ catalog.Params) error {
	t.Report("Restarting the DNS service of the cluster")
	return kubernetes.RestartDNS(ctx, t.Kube)
}

// observation is one look at the environment. A condition is settled when the
// intended state was seen, or fails when it can no longer appear.
type observation func(ctx context.Context, t Target, p catalog.Params) (settled bool, last string, err error)

var conditions = map[string]observation{
	"registryAuthenticationFailure": registryAuthenticationFailure,
	"podEvent":                      podEvent,
	"workloadHealthy":               workloadHealthy,
	"groupEmpty":                    groupEmpty,
	"disruptionBlocked":             disruptionBlocked,
	"subnetExhausted":               subnetExhausted,
	"managementPathBroken":          managementPathBroken,
	"replicasRefused":               replicasRefused,
	"outOfMemory":                   outOfMemory,
	"autoscalerBlind":               autoscalerBlind,
	"addressRefused":                addressRefused,
	"notDeployed":                   notDeployed,
}

// expectInitialState waits until the environment shows the intended starting state
// for the intended reason.
func expectInitialState(ctx context.Context, t Target, p catalog.Params) error {
	observe, ok := conditions[p.Condition]
	if !ok {
		return fmt.Errorf("unknown initial condition %q", p.Condition)
	}
	t.Report("Verifying the starting state")
	wait, cancel := context.WithTimeout(ctx, p.Timeout())
	defer cancel()
	last := "nothing was observed"
	for {
		settled, seen, err := observe(wait, t, p)
		switch {
		case err != nil && wait.Err() == nil:
			return err
		case err == nil && settled:
			return nil
		case seen != "":
			last = seen
		}
		select {
		case <-wait.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("%w within %s: %s", ErrNotDemonstrated, p.Timeout(), last)
		case <-time.After(kubernetes.PollInterval):
		}
	}
}

func (t Target) deployment(ctx context.Context) (*kubernetes.DeploymentState, error) {
	w := t.Scenario.Spec.Workload
	return kubernetes.InspectDeployment(ctx, t.Kube, w.Namespace, w.Deployment)
}

// registryAuthenticationFailure: no Pod runs because the registry refuses the pull.
func registryAuthenticationFailure(ctx context.Context, t Target, _ catalog.Params) (bool, string, error) {
	w := t.Scenario.Spec.Workload
	status, message, err := kubernetes.PullFailure(ctx, t.Kube, w.Namespace, w.Deployment)
	switch {
	case err != nil:
		return false, "", err
	case status == kubernetes.PullUnauthorized:
		return true, "", nil
	case status == kubernetes.PullMissing:
		return false, "", fmt.Errorf("%w: the image is missing: %s", ErrNotDemonstrated, message)
	}
	st, err := t.deployment(ctx)
	if err == nil && st.Ready > 0 {
		err = fmt.Errorf("%w: the workload started successfully", ErrNotDemonstrated)
	}
	return false, message, err
}

// podEvent: the workload is incomplete and its Pods give the expected reason.
func podEvent(ctx context.Context, t Target, p catalog.Params) (bool, string, error) {
	st, err := t.deployment(ctx)
	if err != nil {
		return false, "", err
	}
	if st.Current && st.Ready >= st.Replicas {
		return false, "", fmt.Errorf("%w: the workload is ready", ErrNotDemonstrated)
	}
	w := t.Scenario.Spec.Workload
	match, last, err := kubernetes.PodEvent(ctx, t.Kube, w.Namespace, w.Deployment, p.Reason, regexp.MustCompile(p.Pattern))
	return match != "", last, err
}

// replicasRefused: Kubernetes does not even create some Pods, for the expected reason.
func replicasRefused(ctx context.Context, t Target, p catalog.Params) (bool, string, error) {
	w := t.Scenario.Spec.Workload
	reason, err := kubernetes.ReplicaFailure(ctx, t.Kube, w.Namespace, w.Deployment)
	if err != nil || reason != "" {
		return regexp.MustCompile(p.Pattern).MatchString(reason), reason, err
	}
	return false, "", t.notReady(ctx)
}

// notDeployed: the learner deploys the workload; everything else already runs.
func notDeployed(ctx context.Context, t Target, _ catalog.Params) (bool, string, error) {
	w := t.Scenario.Spec.Workload
	all, err := t.Kube.AppsV1().Deployments(w.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return false, "", err
	}
	for _, d := range all.Items {
		if d.Name == w.Deployment {
			return false, "", fmt.Errorf("%w: %s already exists", ErrNotDemonstrated, d.Name)
		}
		if d.Spec.Replicas == nil || d.Status.ReadyReplicas < *d.Spec.Replicas {
			return false, "Deployment " + d.Name + " is not ready yet", nil
		}
	}
	return true, "", nil
}

// notReady fails when the workload runs completely, so a fault can no longer appear.
func (t Target) notReady(ctx context.Context) error {
	st, err := t.deployment(ctx)
	if err == nil && st.Current && st.Ready >= st.Replicas {
		err = fmt.Errorf("%w: the workload is ready", ErrNotDemonstrated)
	}
	return err
}

// outOfMemory: the application is ended because it needs more memory than it may use.
func outOfMemory(ctx context.Context, t Target, _ catalog.Params) (bool, string, error) {
	if err := t.notReady(ctx); err != nil {
		return false, "", err
	}
	w := t.Scenario.Spec.Workload
	killed, err := kubernetes.OutOfMemory(ctx, t.Kube, w.Namespace, w.Deployment)
	return killed, "no container ran out of memory", err
}

// autoscalerBlind: the workload is healthy, but its autoscaler cannot calculate.
func autoscalerBlind(ctx context.Context, t Target, p catalog.Params) (bool, string, error) {
	if ok, seen, err := workloadHealthy(ctx, t, p); err != nil || !ok {
		return false, seen, err
	}
	w := t.Scenario.Spec.Workload
	all, err := kubernetes.Autoscalers(ctx, t.Kube, w.Namespace, w.Deployment)
	if err != nil || len(all) == 0 {
		return false, "the workload has no autoscaler", err
	}
	active, why := kubernetes.ScalingActive(all[0])
	if active {
		return false, "", fmt.Errorf("%w: the autoscaler works", ErrNotDemonstrated)
	}
	return regexp.MustCompile(p.Pattern).MatchString(why), why, nil
}

// addressRefused: the workload is healthy, but Azure gives its Service no address.
func addressRefused(ctx context.Context, t Target, p catalog.Params) (bool, string, error) {
	if ok, seen, err := workloadHealthy(ctx, t, p); err != nil || !ok {
		return false, seen, err
	}
	w := t.Scenario.Spec.Workload
	s, err := t.Kube.CoreV1().Services(w.Namespace).Get(ctx, p.Service, metav1.GetOptions{})
	if err != nil {
		return false, "", err
	}
	if len(s.Status.LoadBalancer.Ingress) > 0 {
		return false, "", fmt.Errorf("%w: the service has an address", ErrNotDemonstrated)
	}
	match, last, err := kubernetes.ServiceEvent(ctx, t.Kube, w.Namespace, p.Service, regexp.MustCompile(p.Pattern))
	return match != "", last, err
}

// groupEmpty: the learner starts from nothing. A policy that deploys something by
// itself would spoil that.
func groupEmpty(ctx context.Context, t Target, _ catalog.Params) (bool, string, error) {
	found, err := azure.GroupResources(ctx, t.Azure, safety.ResourceGroupID(t.Outputs.SubscriptionID, t.Outputs.ResourceGroupName))
	if err != nil {
		return false, "", err
	}
	if len(found) > 0 {
		return false, "", fmt.Errorf("%w: the resource group already contains %s", ErrNotDemonstrated, found[0].Name)
	}
	return true, "", nil
}

// workloadHealthy: nothing is broken. A request starts from a working environment.
func workloadHealthy(ctx context.Context, t Target, _ catalog.Params) (bool, string, error) {
	st, err := t.deployment(ctx)
	if err != nil {
		return false, "", err
	}
	want := t.Scenario.Spec.Workload.Replicas
	return st.Current && st.Ready >= want, fmt.Sprintf("%d of %d replicas ready", st.Ready, want), nil
}

// disruptionBlocked: the workload is healthy, yet no Pod may be evicted.
func disruptionBlocked(ctx context.Context, t Target, _ catalog.Params) (bool, string, error) {
	st, err := t.deployment(ctx)
	if err != nil {
		return false, "", err
	}
	if st.Ready < st.Replicas {
		return false, fmt.Sprintf("%d of %d replicas ready", st.Ready, st.Replicas), nil
	}
	w := t.Scenario.Spec.Workload
	budgets, err := kubernetes.Budgets(ctx, t.Kube, w.Namespace, w.Deployment)
	if err != nil {
		return false, "", err
	}
	for _, b := range budgets {
		if b.Status.ObservedGeneration >= b.Generation && b.Status.CurrentHealthy >= st.Replicas && b.Status.DisruptionsAllowed == 0 {
			return true, "", nil
		}
	}
	return false, "no disruption budget blocks the workload", nil
}

// subnetExhausted: Pods do not fit, and no node pool can grow in its subnet.
func subnetExhausted(ctx context.Context, t Target, p catalog.Params) (bool, string, error) {
	cluster, err := azure.ReadCluster(ctx, t.Azure, t.Outputs.AKS.ResourceID)
	if err != nil {
		return false, "", err
	}
	room, err := azure.SubnetRoom(ctx, t.Azure, cluster)
	if err != nil {
		return false, "", err
	}
	for pool, r := range room {
		if r.Fits() {
			return false, "", fmt.Errorf("%w: the subnet of node pool %s still has room", ErrNotDemonstrated, pool)
		}
	}
	p.Reason, p.Pattern = "FailedScheduling", "Too many pods"
	return podEvent(ctx, t, p)
}

// managementPathBroken: the management VM cannot resolve the private API server.
func managementPathBroken(ctx context.Context, t Target, p catalog.Params) (bool, string, error) {
	vm, err := t.Outputs.Resource(p.VM)
	if err != nil {
		return false, "", err
	}
	cluster, err := azure.ReadCluster(ctx, t.Azure, t.Outputs.AKS.ResourceID)
	if err != nil {
		return false, "", err
	}
	probe, err := azure.ProbeAPI(ctx, t.Azure, vm.ResourceID, cluster.APIHost())
	if err != nil {
		return false, "", err
	}
	if probe.Address == "" {
		return true, "", nil
	}
	return false, "", fmt.Errorf("%w: the management VM already resolves the API server", ErrNotDemonstrated)
}
