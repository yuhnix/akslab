package validation

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/safety"
)

// These checks follow a learner who builds a cluster from nothing. That something
// does not exist yet is a normal answer here, not an error.

// defaultServices is the range AKS uses for Services unless told otherwise.
var defaultServices = netip.MustParsePrefix("10.0.0.0/16")

// subnetReady passes when the node subnet exists in the range of the customer.
func subnetReady(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	res, err := t.Outputs.Resource(p.Subnet)
	if err != nil {
		return verdict{}, err
	}
	allowed, err := netip.ParsePrefix(p.CIDR)
	if err != nil {
		return verdict{}, err
	}
	s, err := azure.GetSubnet(ctx, t.Azure, res.ResourceID)
	if errors.Is(err, azure.ErrNotFound) {
		return fail("The network or its subnet does not exist yet.", "expected "+res.ResourceID)
	}
	if err != nil {
		return verdict{}, err
	}
	got, err := netip.ParsePrefix(s.Prefix())
	if err != nil {
		return verdict{}, err
	}
	evidence := "subnet " + res.Name + " has " + got.String()
	switch {
	case got.Overlaps(defaultServices):
		return fail("The subnet overlaps the range that AKS uses for Services.", evidence)
	case !allowed.Contains(got.Addr()) || got.Bits() < allowed.Bits():
		return fail("The subnet is outside the range of the customer.", evidence, "allowed "+allowed.String())
	case got.Bits() > p.MaxPrefixLength:
		return fail("The subnet is too small to grow.", evidence, fmt.Sprintf("at least a /%d is requested", p.MaxPrefixLength))
	}
	return pass("The network is ready for nodes.", evidence)
}

const joinSubnet = "Microsoft.Network/virtualNetworks/subnets/join/action"

// networkIdentity passes when the cluster identity may use the network, and only it.
func networkIdentity(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	id, err := t.Outputs.Resource(p.Identity)
	if err != nil {
		return verdict{}, err
	}
	vnet, err := t.Outputs.Resource(p.VNet)
	if err != nil {
		return verdict{}, err
	}
	subnet, err := t.Outputs.Resource(p.Subnet)
	if err != nil {
		return verdict{}, err
	}
	principal, err := azure.IdentityPrincipal(ctx, t.Azure, id.ResourceID)
	if errors.Is(err, azure.ErrNotFound) {
		return fail("The identity for the cluster does not exist yet.", "expected "+id.Name)
	}
	if err != nil {
		return verdict{}, err
	}
	grants, complete, err := t.Azure.EffectiveGrants(ctx, subnet.ResourceID, principal)
	if err != nil {
		return verdict{}, err
	}
	grants = slices.DeleteFunc(grants, func(g azure.Grant) bool { return !g.Allows(joinSubnet) })
	if len(grants) == 0 {
		return fail("The identity exists, but it may not use the network yet. "+propagation, describe(nil, complete)...)
	}
	for _, g := range grants {
		if !safety.InScope(g.Scope, vnet.ResourceID) {
			return fail("The identity has more access than this network.", describeGrant(g))
		}
	}
	return pass("The identity may use this network and nothing else.", describe(grants, complete)...)
}

// clusterAsOrdered passes when the cluster has every property that was agreed. It
// names what is missing, because a tutorial explains rather than examines.
func clusterAsOrdered(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	id, err := t.Outputs.Resource(p.Identity)
	if err != nil {
		return verdict{}, err
	}
	subnet, err := t.Outputs.Resource(p.Subnet)
	if err != nil {
		return verdict{}, err
	}
	k, err := t.cluster(ctx)
	if errors.Is(err, azure.ErrNotFound) {
		return fail("The cluster does not exist yet.", "expected "+t.Outputs.AKS.Name)
	}
	if err != nil {
		return verdict{}, err
	}
	c := k.Properties
	switch c.ProvisioningState {
	case "Succeeded":
	case "Failed", "Canceled":
		return fail("Creating the cluster failed. Delete it, and look at the error of the command.", "state "+c.ProvisioningState)
	default:
		return fail("Azure is still working on the cluster. That usually takes 5 to 10 minutes.", "state "+c.ProvisioningState)
	}

	// These cannot be changed on an existing cluster.
	var permanent []string
	if !strings.EqualFold(c.NodeResourceGroup, t.Outputs.NodeResourceGroupName) {
		permanent = append(permanent, "the node resource group is "+c.NodeResourceGroup+" instead of "+t.Outputs.NodeResourceGroupName)
	}
	if !strings.EqualFold(c.Network.PluginMode, "overlay") {
		permanent = append(permanent, "Pods do not use an overlay network")
	}
	nodes := 0
	for _, pool := range c.AgentPools {
		nodes += max(pool.Count, pool.MaxCount)
		if !strings.EqualFold(pool.SubnetID, subnet.ResourceID) {
			permanent = append(permanent, "node pool "+pool.Name+" is not in subnet "+subnet.Name)
		}
		if !strings.EqualFold(pool.VMSize, t.NodeVMSize) {
			permanent = append(permanent, "node pool "+pool.Name+" uses size "+pool.VMSize+" instead of "+t.NodeVMSize)
		}
	}
	if len(permanent) > 0 {
		return fail("The cluster differs from the order in a way that cannot be changed simply. Delete it and create it again.", permanent...)
	}

	var open []string
	want := func(ok bool, what string) {
		if !ok {
			open = append(open, what)
		}
	}
	want(k.UsesIdentity(id.ResourceID), "the cluster does not use identity "+id.Name)
	want(c.AAD.AzureRBAC, "access is not decided by Azure roles")
	want(c.DisableLocal, "local accounts are enabled")
	want(strings.EqualFold(k.SKU.Tier, "Free"), "the control plane has the paid tier "+k.SKU.Tier)
	want(nodes <= p.MaxNodes, fmt.Sprintf("the cluster has or may get %d nodes; %d was priced", nodes, p.MaxNodes))
	want(len(t.AuthorizedIPRanges) == 0 || len(c.API.AuthorizedIPRanges) > 0, "the Kubernetes API accepts connections from every address")
	if len(open) > 0 {
		return fail("The cluster runs, but it is not finished. You can change this with `az aks update` or `az aks scale`.", open...)
	}
	return pass("The cluster is what the customer ordered.", "Kubernetes "+c.Version, fmt.Sprintf("%d node(s) of size %s", nodes, t.NodeVMSize))
}

// clusterAccess passes when the learner's own account can work in the cluster.
func clusterAccess(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	nodes, err := t.Kube.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
		return fail("The cluster knows who you are, but you have no permission in it yet. " + propagation)
	}
	if err != nil {
		return verdict{}, err
	}
	ready := 0
	for _, n := range nodes.Items {
		if slices.ContainsFunc(n.Status.Conditions, func(c corev1.NodeCondition) bool {
			return c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue
		}) {
			ready++
		}
	}
	if ready < p.MinNodes {
		return fail("You have access, but the node is not Ready yet.", fmt.Sprintf("%d of %d nodes ready", ready, p.MinNodes))
	}
	return pass("You have access and the node is Ready.", fmt.Sprintf("%d node(s) ready", ready))
}

// deployed passes when the application runs with the settings a customer needs.
func deployed(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	img, ok := t.Scenario.Image(p.Image)
	if !ok {
		return verdict{}, fmt.Errorf("unknown image %q", p.Image)
	}
	d, err := t.Kube.AppsV1().Deployments(w.Namespace).Get(ctx, w.Deployment, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fail("The application is not deployed yet.", "expected Deployment "+w.Deployment+" in namespace "+w.Namespace)
	}
	if err != nil {
		return verdict{}, err
	}
	if open := missingSettings(d, img.Source, w.Replicas); len(open) > 0 {
		return fail("The Deployment exists, but settings are missing.", open...)
	}
	evidence := fmt.Sprintf("%d of %d replicas ready", d.Status.ReadyReplicas, *d.Spec.Replicas)
	if d.Status.ObservedGeneration < d.Generation || d.Status.ReadyReplicas < w.Replicas {
		return fail("The application is still starting. If this lasts, `kubectl describe pod` tells why.", evidence)
	}
	return pass("The application runs on every replica.", evidence)
}

func missingSettings(d *appsv1.Deployment, image string, replicas int32) []string {
	var open []string
	if d.Spec.Replicas == nil || *d.Spec.Replicas < replicas {
		open = append(open, fmt.Sprintf("fewer than %d replicas", replicas))
	}
	if len(d.Spec.Template.Spec.Containers) != 1 {
		return append(open, "exactly one container is expected")
	}
	c := d.Spec.Template.Spec.Containers[0]
	if c.Image != image {
		open = append(open, "the image is not the pinned one from the instructions")
	}
	if c.ReadinessProbe == nil {
		open = append(open, "there is no readiness probe")
	}
	if c.Resources.Requests.Cpu().IsZero() || c.Resources.Requests.Memory().IsZero() {
		open = append(open, "CPU or memory requests are missing")
	}
	return open
}

// reachable passes when a load balancer serves the application, but not everyone.
func reachable(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	services, err := t.published(ctx)
	if err != nil {
		return verdict{}, err
	}
	if len(services) == 0 {
		return fail("There is no Service of type LoadBalancer yet.")
	}
	last := verdict{}
	for _, s := range services {
		name := "service " + s.Name
		if len(s.Spec.LoadBalancerSourceRanges) == 0 || slices.ContainsFunc(s.Spec.LoadBalancerSourceRanges, func(r string) bool { return strings.HasSuffix(strings.TrimSpace(r), "/0") }) {
			return fail("The application is open to the whole internet. The customer wants to see it alone first.", name)
		}
		reaches, err := kubernetes.ServiceReaches(ctx, t.Kube, &s, t.Scenario.Spec.Workload.Deployment, int32(p.Port)) //nolint:gosec // at most 65535, by schema
		if err != nil {
			return verdict{}, err
		}
		ingress := s.Status.LoadBalancer.Ingress
		switch {
		case !reaches:
			last = verdict{Fail, fmt.Sprintf("The Service does not lead port %d to the application.", p.Port), []string{name}}
		case len(ingress) == 0 || ingress[0].IP == "":
			last = verdict{Fail, "Azure is still assigning an address. Try again in a minute.", []string{name}}
		default:
			return pass("The application is online. Open it in your browser.", "http://"+ingress[0].IP)
		}
	}
	return last, nil
}
