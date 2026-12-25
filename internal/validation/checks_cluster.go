package validation

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
)

const systemTaint = "CriticalAddonsOnly=true:NoSchedule"

func (t Target) cluster(ctx context.Context) (*azure.Cluster, error) {
	return azure.ReadCluster(ctx, t.Azure, t.Outputs.AKS.ResourceID)
}

// nodePool passes when a user pool with the requested properties exists.
func nodePool(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	key, value, _ := strings.Cut(p.Label, "=")
	var evidence []string
	for _, pool := range k.Properties.AgentPools {
		if !strings.EqualFold(pool.Mode, "User") {
			continue
		}
		var missing []string
		if pool.Labels[key] != value {
			missing = append(missing, "label")
		}
		if !slices.Contains(pool.Taints, p.Taint) {
			missing = append(missing, "taint")
		}
		if !pool.AutoScaling || pool.MinCount != p.MinNodes || pool.MaxCount != p.MaxNodes {
			missing = append(missing, "autoscaler range")
		}
		if pool.ProvisioningState != "Succeeded" {
			missing = append(missing, "finished provisioning (state "+pool.ProvisioningState+")")
		}
		if len(missing) == 0 {
			return pass("A dedicated user node pool has the requested properties.", "node pool "+pool.Name)
		}
		evidence = append(evidence, "node pool "+pool.Name+" lacks: "+strings.Join(missing, ", "))
	}
	if evidence == nil {
		return fail("The cluster has no user node pool.")
	}
	return fail("No user node pool has all requested properties.", evidence...)
}

// systemPoolReserved passes while system pools refuse application Pods.
func systemPoolReserved(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	for _, pool := range k.Properties.AgentPools {
		if strings.EqualFold(pool.Mode, "System") && !slices.Contains(pool.Taints, systemTaint) {
			return fail("The system node pool is no longer reserved for system components.", "node pool "+pool.Name)
		}
	}
	return pass("The system node pool is still reserved for system components.")
}

// subnetHeadroom passes when a pool that runs the application can still grow.
func subnetHeadroom(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	room, err := azure.SubnetRoom(ctx, t.Azure, k)
	if err != nil {
		return verdict{}, err
	}
	nodes, err := workloadNodes(ctx, t)
	if err != nil {
		return verdict{}, err
	}
	labels, err := kubernetes.NodesByName(ctx, t.Kube)
	if err != nil {
		return verdict{}, err
	}
	pools := map[string]bool{}
	for _, n := range nodes {
		pools[labels[n][kubernetes.PoolLabel]] = true
	}
	var evidence []string
	for _, p := range k.Properties.AgentPools {
		r, ok := room[p.Name]
		if !pools[p.Name] || !ok {
			continue
		}
		note := fmt.Sprintf("node pool %s: %d of %d addresses reserved, %d per node", p.Name, r.Used, r.Usable, r.PerNode)
		if r.Fits() {
			return pass("A node pool that runs the application has room for another node.", note)
		}
		evidence = append(evidence, note)
	}
	return fail("No node pool that runs the application can get another node in its subnet.", evidence...)
}

// clusterHealthy passes when the cluster and its pools are not in a failed state.
func clusterHealthy(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	evidence := []string{"cluster: " + k.Properties.ProvisioningState}
	ok := k.Properties.ProvisioningState == "Succeeded"
	for _, p := range k.Properties.AgentPools {
		evidence = append(evidence, "node pool "+p.Name+": "+p.ProvisioningState)
		ok = ok && p.ProvisioningState == "Succeeded"
	}
	if !ok {
		return fail("An operation on the cluster is still running or has failed.", evidence...)
	}
	return pass("The cluster and every node pool are healthy.", evidence...)
}

// upgraded passes when everything runs one minor version above the start.
func upgraded(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	start := azure.Minor(t.KubernetesVersion)
	if start < 0 {
		return verdict{}, fmt.Errorf("session has no usable start version %q", t.KubernetesVersion)
	}
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	evidence := []string{"started at " + t.KubernetesVersion, "control plane " + k.Properties.Version}
	ok := azure.Minor(k.Properties.Version) == start+1
	for _, p := range k.Properties.AgentPools {
		evidence = append(evidence, "node pool "+p.Name+" "+p.Version)
		ok = ok && azure.Minor(p.Version) == start+1
	}
	if !ok {
		return fail("The control plane and all node pools must run the next minor version.", evidence...)
	}
	return pass("The control plane and all node pools run the next minor version.", evidence...)
}

// stillPrivate passes while the API server has no public way in.
func stillPrivate(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	api := k.Properties.API
	switch {
	case !api.Private:
		return fail("The Kubernetes API is no longer private.")
	case api.PublicFQDN == nil || *api.PublicFQDN:
		return fail("The Kubernetes API has a public DNS name.")
	case !api.RunCommandDisabled:
		return fail("Commands can be run in the cluster around its private endpoint.")
	}
	return pass("The Kubernetes API is reachable through its private endpoint only.")
}

// vmReachesAPI passes when the management VM gets an answer from the API server.
func vmReachesAPI(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	vm, err := t.Outputs.Resource(p.VM)
	if err != nil {
		return verdict{}, err
	}
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	probe, err := azure.ProbeAPI(ctx, t.Azure, vm.ResourceID, k.APIHost())
	if err != nil {
		return verdict{}, err
	}
	switch {
	case probe.Address == "":
		return fail("The management VM cannot resolve the name of the API server.")
	case !probe.Reached():
		return fail("The management VM resolves the API server but gets no answer from it.", "address "+probe.Address, "HTTP status "+probe.Status)
	}
	return pass("The management VM reaches the API server on its private address.", "address "+probe.Address, "HTTP status "+probe.Status)
}
