package validation

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/safety"
)

// These checks follow the tutorials about services around a cluster. As in
// checks_tutorial.go, something that does not exist yet is a normal answer, and the
// feedback says exactly what is missing.

func (t Target) group() string {
	return "/subscriptions/" + t.Outputs.SubscriptionID + "/resourceGroups/" + t.Outputs.ResourceGroupName
}

const busy = "Azure is still working on it. Try again in a minute."

// GitOps

// gitopsExtension passes when Flux is installed as a cluster extension.
func gitopsExtension(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	all, err := azure.Extensions(ctx, t.Azure, t.Outputs.AKS.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	for _, e := range all {
		if !strings.EqualFold(e.Properties.Type, "microsoft.flux") {
			continue
		}
		evidence := "extension " + e.Name + ", state " + e.Properties.ProvisioningState
		switch e.Properties.ProvisioningState {
		case "Succeeded":
			return pass("Flux runs in the cluster.", evidence)
		case "Failed":
			return fail("Installing Flux failed. Delete the extension, and look at the error of the command.", evidence)
		}
		return fail(busy, evidence)
	}
	return fail("The cluster does not have the extension microsoft.flux yet.")
}

// gitopsConfiguration passes when the cluster follows a Git repository and agrees with it.
func gitopsConfiguration(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	all, err := azure.FluxConfigurations(ctx, t.Azure, t.Outputs.AKS.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	if len(all) == 0 {
		return fail("The cluster does not follow a repository yet.")
	}
	last := verdict{}
	for _, f := range all {
		p := f.Properties
		u, err := url.Parse(p.GitRepository.URL)
		evidence := []string{"configuration " + f.Name, "repository " + p.GitRepository.URL, "state " + p.ComplianceState}
		switch {
		case p.GitRepository.URL == "" || err != nil || u.Scheme == "http":
			last = verdict{Fail, "The configuration does not follow a Git repository over a safe connection.", evidence}
		case p.Suspend:
			last = verdict{Fail, "The configuration is suspended, so nothing is kept in step.", evidence}
		case p.ComplianceState != "Compliant":
			last = verdict{Fail, "The cluster does not agree with the repository yet. If this lasts, `az k8s-configuration flux show` tells why.", evidence}
		default:
			return pass("The cluster follows the repository and agrees with it.", evidence...)
		}
	}
	return last, nil
}

const fluxLabel = "kustomize.toolkit.fluxcd.io/name"

// managedByGit passes when Flux made the workload, in at least this size, and removed
// what left the repository.
func managedByGit(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	api := t.Kube.AppsV1().Deployments(w.Namespace)
	d, err := api.Get(ctx, w.Deployment, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fail("The application does not exist yet.", "expected Deployment "+w.Deployment+" in namespace "+w.Namespace)
	}
	if err != nil {
		return verdict{}, err
	}
	if d.Labels[fluxLabel] == "" {
		return fail("The application exists, but Flux did not make it. Delete it and let Flux create it from the repository.")
	}
	evidence := fmt.Sprintf("%d of %d replicas ready", d.Status.ReadyReplicas, *d.Spec.Replicas)
	if *d.Spec.Replicas < p.MinReplicas {
		return fail(fmt.Sprintf("The application should have %d replicas, as the repository describes.", p.MinReplicas), evidence)
	}
	if d.Status.ObservedGeneration < d.Generation || d.Status.ReadyReplicas < p.MinReplicas {
		return fail("The application is still starting.", evidence)
	}
	if p.Name != "" {
		_, err := api.Get(ctx, p.Name, metav1.GetOptions{})
		if err == nil {
			return fail("Something that is no longer in the repository still runs. Only a kustomization with `prune` cleans up.", "Deployment "+p.Name)
		}
		if !apierrors.IsNotFound(err) {
			return verdict{}, err
		}
	}
	return pass("The cluster runs what the repository describes.", evidence)
}

// Service mesh

// serviceMesh passes when the Istio add-on is on.
func serviceMesh(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	m := k.Properties.ServiceMesh
	switch {
	case m.Mode != "Istio":
		return fail("The Istio add-on is not enabled yet.")
	case k.Properties.ProvisioningState != "Succeeded":
		return fail(busy, "state "+k.Properties.ProvisioningState)
	}
	return pass("The control plane of the mesh runs.", m.Istio.Revisions...)
}

const proxy = "istio-proxy"

// inMesh passes when every running Pod of the applications has a proxy.
func inMesh(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	pods, err := t.Kube.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	count := 0
	var without, starting []string
	for _, p := range pods.Items {
		if p.DeletionTimestamp != nil || p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
			continue
		}
		count++
		// Recent versions run the proxy as an init container that keeps running.
		all := append(slices.Clone(p.Spec.Containers), p.Spec.InitContainers...)
		ready := slices.ContainsFunc(p.Status.Conditions, func(c corev1.PodCondition) bool { return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue })
		switch {
		case !slices.ContainsFunc(all, func(c corev1.Container) bool { return c.Name == proxy }):
			without = append(without, "Pod "+p.Name)
		case !ready:
			starting = append(starting, "Pod "+p.Name)
		}
	}
	switch {
	case count == 0:
		return fail("No Pods are running.")
	case len(without) > 0:
		return fail("These Pods have no proxy. The namespace needs the label of the installed revision, and Pods get a proxy only when they start.", without...)
	case len(starting) > 0:
		return fail("Every Pod has a proxy, but not all are ready.", starting...)
	}
	return pass("Every Pod takes part in the mesh.", fmt.Sprintf("%d Pods", count))
}

// strictTLS passes when the namespace refuses unencrypted connections.
func strictTLS(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	all, err := kubernetes.PeerAuthentications(ctx, t.Kube, t.Scenario.Spec.Workload.Namespace)
	if err != nil {
		return verdict{}, err
	}
	strict := false
	for _, a := range all {
		exception := a.Spec.MTLS.Mode == "PERMISSIVE" || a.Spec.MTLS.Mode == "DISABLE"
		for _, p := range a.Spec.Ports {
			exception = exception || p.Mode == "PERMISSIVE" || p.Mode == "DISABLE"
		}
		if exception {
			return fail("A setting still accepts unencrypted connections.", "PeerAuthentication "+a.Name)
		}
		everyone := a.Spec.Selector == nil || len(a.Spec.Selector.MatchLabels)+len(a.Spec.Selector.MatchExpressions) == 0
		strict = strict || everyone && a.Spec.MTLS.Mode == "STRICT"
	}
	if !strict {
		return fail("The namespace still accepts unencrypted connections: no PeerAuthentication for the whole namespace has mode STRICT.")
	}
	return pass("Only encrypted connections with a known sender are accepted.")
}

// names lists how a Service can be called.
func names(service, ns string) []string {
	return []string{service, service + "." + ns, service + "." + ns + ".svc", service + "." + ns + ".svc.cluster.local"}
}

// trafficSplit passes when the mesh sends the agreed share of requests for a Service to
// one Deployment, and the rest to another.
func trafficSplit(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	routes, err := kubernetes.VirtualServices(ctx, t.Kube, ns)
	if err != nil {
		return verdict{}, err
	}
	rules, err := kubernetes.DestinationRules(ctx, t.Kube, ns)
	if err != nil {
		return verdict{}, err
	}
	backends, err := t.behind(ctx, p.Service)
	if err != nil {
		return verdict{}, err
	}
	known := names(p.Service, ns)
	is := func(host string) bool { return slices.Contains(known, host) }

	subsets := map[string]map[string]string{}
	for _, r := range rules {
		if is(r.Spec.Host) {
			for _, s := range r.Spec.Subsets {
				subsets[s.Name] = s.Labels
			}
		}
	}
	for _, v := range routes {
		if !slices.ContainsFunc(v.Spec.Hosts, is) || len(v.Spec.Gateways) > 0 && !slices.Contains(v.Spec.Gateways, "mesh") {
			continue
		}
		if len(v.Spec.HTTP) == 0 || len(v.Spec.HTTP[0].Match) > 0 {
			return fail("The first route does not apply to every request.", "VirtualService "+v.Name)
		}
		share := map[string]int32{}
		for _, r := range v.Spec.HTTP[0].Route {
			labels, ok := subsets[r.Destination.Subset]
			if !is(r.Destination.Host) || !ok {
				return fail("A route leads to a subset that no DestinationRule describes, so those requests fail.", "subset "+r.Destination.Subset)
			}
			hit := ""
			for _, d := range backends {
				if kubernetes.Selects(&metav1.LabelSelector{MatchLabels: labels}, d.Spec.Template.Labels, ns) {
					if hit != "" {
						return fail("A subset contains both versions.", "subset "+r.Destination.Subset)
					}
					hit = d.Name
				}
			}
			if hit == "" {
				return fail("A subset contains no Pods, so those requests fail.", "subset "+r.Destination.Subset)
			}
			share[hit] += r.Weight
		}
		var total int32
		var evidence []string
		for _, d := range backends {
			total += share[d.Name]
			evidence = append(evidence, fmt.Sprintf("%s: %d%%", d.Name, share[d.Name]))
		}
		if total != 100 || share[p.Deployment] != p.Percent {
			return fail(fmt.Sprintf("The new version should get %d%% of the requests.", p.Percent), evidence...)
		}
		return pass("The mesh divides the requests as agreed.", evidence...)
	}
	return fail("No VirtualService decides about requests to this Service yet. Kubernetes spreads them over all Pods.", "service "+p.Service)
}

// behind lists the Deployments whose Pods a Service leads to.
func (t Target) behind(ctx context.Context, service string) ([]appsv1.Deployment, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	s, err := t.Kube.CoreV1().Services(ns).Get(ctx, service, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	all, err := t.Kube.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all.Items, func(d appsv1.Deployment) bool {
		return !kubernetes.Selects(&metav1.LabelSelector{MatchLabels: s.Spec.Selector}, d.Spec.Template.Labels, ns)
	}), nil
}

// meshAuthorization passes when only the service account of the application may call
// what is behind a Service.
func meshAuthorization(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	policies, err := kubernetes.AuthorizationPolicies(ctx, t.Kube, w.Namespace)
	if err != nil {
		return verdict{}, err
	}
	backends, err := t.behind(ctx, p.Service)
	if err != nil {
		return verdict{}, err
	}
	allowed := func(principals, accounts []string) bool {
		if len(principals)+len(accounts) == 0 {
			return false
		}
		return !slices.ContainsFunc(principals, func(s string) bool {
			return !strings.HasSuffix(s, "/ns/"+w.Namespace+"/sa/"+w.ServiceAccount) || strings.HasPrefix(s, "*/ns")
		}) &&
			!slices.ContainsFunc(accounts, func(s string) bool { return s != w.ServiceAccount && s != w.Namespace+"/"+w.ServiceAccount })
	}
	for _, d := range backends {
		found := false
		for _, a := range policies {
			if a.Spec.Action != "" && a.Spec.Action != "ALLOW" || !kubernetes.Selects(a.Spec.Selector, d.Spec.Template.Labels, w.Namespace) {
				continue
			}
			for _, r := range a.Spec.Rules {
				found = true
				if len(r.From) == 0 {
					return fail("A rule does not say who may call, so everybody may.", "AuthorizationPolicy "+a.Name)
				}
				for _, f := range r.From {
					if !allowed(f.Source.Principals, f.Source.ServiceAccounts) {
						return fail("A rule lets in more than the application.", "AuthorizationPolicy "+a.Name)
					}
				}
			}
		}
		if !found {
			return fail("Everybody in the mesh can still call this, or nobody can: no policy allows the application by its service account.", "Deployment "+d.Name)
		}
	}
	return pass("Only the application may call it.", "service account "+w.ServiceAccount)
}

// Cilium

// advancedNetworking passes when Cilium may look at names and HTTP.
func advancedNetworking(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	a := k.Properties.Network.Advanced
	switch {
	case !a.Enabled || !a.Security.Enabled:
		return fail("Advanced Container Networking Services is not enabled yet.")
	case a.Security.Policies != "L7":
		return fail("The service is on, but policies cannot look at HTTP yet.", "advanced network policies: "+a.Security.Policies)
	case k.Properties.ProvisioningState != "Succeeded":
		return fail(busy, "state "+k.Properties.ProvisioningState)
	}
	return pass("Policies can look at names and at HTTP.")
}

func everyPod(s *metav1.LabelSelector) bool {
	return s != nil && len(s.MatchLabels)+len(s.MatchExpressions) == 0
}

// closedByDefault passes when nothing goes in or out unless a policy allows it.
func closedByDefault(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	plain, err := t.Kube.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	cilium, err := kubernetes.CiliumPolicies(ctx, t.Kube, ns)
	if err != nil {
		return verdict{}, err
	}
	in, out := false, false
	for _, p := range plain.Items {
		if everyPod(&p.Spec.PodSelector) {
			// Without policyTypes a policy is about incoming traffic.
			in = in || len(p.Spec.Ingress) == 0 && (len(p.Spec.PolicyTypes) == 0 || slices.Contains(p.Spec.PolicyTypes, "Ingress"))
			out = out || len(p.Spec.Egress) == 0 && slices.Contains(p.Spec.PolicyTypes, "Egress")
		}
	}
	closes := func(rules []kubernetes.CiliumRule) bool {
		return len(rules) > 0 && !slices.ContainsFunc(rules, func(r kubernetes.CiliumRule) bool { return !r.Empty() })
	}
	for _, p := range cilium {
		if everyPod(p.Spec.Endpoints) {
			in, out = in || closes(p.Spec.Ingress), out || closes(p.Spec.Egress)
		}
	}
	switch {
	case !in && !out:
		return fail("No policy closes the namespace yet.")
	case !in:
		return fail("Traffic into the Pods is still open by default.")
	case !out:
		return fail("Traffic out of the Pods is still open by default.")
	}
	return pass("Nothing goes in or out unless a policy allows it.")
}

// stranger is a Pod that no policy should know.
var stranger = map[string]string{"app.kubernetes.io/name": "something-else"}

// httpPolicy passes when only the application may reach a Deployment, and only with one
// method on one path.
func httpPolicy(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	app, err := t.workload(ctx)
	if err != nil {
		return verdict{}, err
	}
	backend, err := t.Kube.AppsV1().Deployments(ns).Get(ctx, p.Deployment, metav1.GetOptions{})
	if err != nil {
		return verdict{}, err
	}
	own, target := app.Spec.Template.Labels, backend.Spec.Template.Labels
	plain, err := t.Kube.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	for _, n := range plain.Items {
		if kubernetes.Selects(&n.Spec.PodSelector, target, ns) && len(n.Spec.Ingress) > 0 {
			return fail("A policy without HTTP rules opens the door as well, for every request.", "NetworkPolicy "+n.Name)
		}
	}
	cilium, err := kubernetes.CiliumPolicies(ctx, t.Kube, ns)
	if err != nil {
		return verdict{}, err
	}
	open := false
	for _, c := range cilium {
		if !kubernetes.Selects(c.Spec.Endpoints, target, ns) {
			continue
		}
		name := "CiliumNetworkPolicy " + c.Name
		for _, r := range c.Spec.Ingress {
			if r.Empty() {
				continue
			}
			if len(r.FromEntities)+len(r.FromCIDR)+len(r.FromCIDRSet) > 0 || len(r.FromEndpoints) == 0 {
				return fail("A rule lets in more than the application.", name)
			}
			for _, from := range r.FromEndpoints {
				if kubernetes.Selects(&from, stranger, ns) || kubernetes.Selects(&from, stranger, "elsewhere") || !kubernetes.Selects(&from, own, ns) {
					return fail("A rule lets in other Pods than the application.", name)
				}
			}
			if len(r.ToPorts) == 0 {
				return fail("A rule opens every port.", name)
			}
			for _, ports := range r.ToPorts {
				if len(ports.Ports) != 1 || ports.Ports[0].Port != strconv.Itoa(p.Port) {
					return fail(fmt.Sprintf("A rule opens something else than port %d.", p.Port), name)
				}
				if len(ports.Rules.HTTP) == 0 {
					return fail("The application gets in, but may still send any request.", name)
				}
				for _, h := range ports.Rules.HTTP {
					if h.Method != p.Method || strings.Trim(h.Path, "^$") != p.Path {
						return fail(fmt.Sprintf("Only %s %s is agreed.", p.Method, p.Path), name, "allows "+h.Method+" "+h.Path)
					}
				}
			}
			open = true
		}
	}
	if !open {
		return fail("No policy lets the application in yet.", "Deployment "+p.Deployment)
	}
	return pass("The application may read and do nothing else.", p.Method+" "+p.Path)
}

// namePolicy passes when the application may reach one name outside the cluster.
func namePolicy(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	app, err := t.workload(ctx)
	if err != nil {
		return verdict{}, err
	}
	own := app.Spec.Template.Labels
	plain, err := t.Kube.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	for _, n := range plain.Items {
		if !kubernetes.Selects(&n.Spec.PodSelector, own, ns) {
			continue
		}
		for _, r := range n.Spec.Egress {
			if len(r.To) == 0 || slices.ContainsFunc(r.To, func(to networkingv1.NetworkPolicyPeer) bool { return to.IPBlock != nil }) {
				return fail("A policy opens the way to addresses instead of one name.", "NetworkPolicy "+n.Name)
			}
		}
	}
	cilium, err := kubernetes.CiliumPolicies(ctx, t.Kube, ns)
	if err != nil {
		return verdict{}, err
	}
	named, looksUp := false, false
	for _, c := range cilium {
		if !kubernetes.Selects(c.Spec.Endpoints, own, ns) {
			continue
		}
		name := "CiliumNetworkPolicy " + c.Name
		for _, r := range c.Spec.Egress {
			if r.Empty() {
				continue
			}
			inside := len(r.ToEndpoints) > 0 || len(r.ToServices) > 0
			if len(r.ToCIDR)+len(r.ToCIDRSet) > 0 || !inside && len(r.ToFQDNs) == 0 ||
				slices.ContainsFunc(r.ToEntities, func(e string) bool { return e == "world" || e == "all" }) {
				return fail("A rule opens the way to more than one name.", name)
			}
			for _, ports := range r.ToPorts {
				looksUp = looksUp || inside && len(ports.Rules.DNS) > 0
			}
			for _, f := range r.ToFQDNs {
				if f.Pattern != "" || !strings.EqualFold(f.Name, p.FQDN) {
					return fail("A rule allows another name than the agreed one.", name, f.Name+f.Pattern)
				}
				if len(r.ToPorts) == 0 || slices.ContainsFunc(r.ToPorts, func(ports kubernetes.CiliumPorts) bool {
					return len(ports.Ports) != 1 || ports.Ports[0].Port != strconv.Itoa(p.Port)
				}) {
					return fail(fmt.Sprintf("Only port %d of this name is agreed.", p.Port), name)
				}
				named = true
			}
		}
	}
	switch {
	case !named:
		return fail("No policy allows the application to reach the name yet.", p.FQDN)
	case !looksUp:
		return fail("The name is allowed, but Cilium cannot see which addresses belong to it. It has to follow the DNS questions of the application.", "a rule to kube-dns with `rules: dns`")
	}
	return pass("The application may reach one name outside the cluster.", p.FQDN)
}

// Observability

// one returns the only resource of a type in the group.
func (t Target) one(ctx context.Context, kind string) (*azure.GenericResource, error) {
	all, err := azure.OfType(ctx, t.Azure, t.group(), kind)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return &all[0], nil
}

const (
	typeWorkspace = "Microsoft.Monitor/accounts"
	typeGrafana   = "Microsoft.Dashboard/grafana"
	typeRules     = "Microsoft.AlertsManagement/prometheusRuleGroups"
	typeModels    = "Microsoft.CognitiveServices/accounts"
	typeIdentity  = "Microsoft.ManagedIdentity/userAssignedIdentities"
)

// monitorWorkspace passes when there is a place for metrics.
func monitorWorkspace(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	w, err := t.one(ctx, typeWorkspace)
	if err != nil {
		return verdict{}, err
	}
	if w == nil {
		return fail("There is no Azure Monitor workspace in the resource group yet.")
	}
	return pass("There is a place for metrics.", "workspace "+w.Name)
}

// grafanaReady passes when there is a managed Grafana without stored keys.
func grafanaReady(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	r, err := t.one(ctx, typeGrafana)
	if err != nil {
		return verdict{}, err
	}
	if r == nil {
		return fail("There is no Azure Managed Grafana in the resource group yet.")
	}
	g, err := azure.GetGrafana(ctx, t.Azure, r.ID)
	if err != nil {
		return verdict{}, err
	}
	switch {
	case g.Properties.ProvisioningState != "Succeeded":
		return fail(busy, "state "+g.Properties.ProvisioningState)
	case strings.EqualFold(g.Properties.APIKey, "Enabled"):
		return fail("Grafana accepts stored keys. People sign in with their own account here.", "API keys are enabled")
	}
	return pass("Grafana is ready. Open it in your browser.", g.Properties.Endpoint)
}

// managedPrometheus passes when the metrics of the cluster go to the workspace, and
// Grafana reads them there.
func managedPrometheus(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	switch {
	case !k.Properties.Monitor.Metrics.Enabled:
		return fail("The cluster does not send metrics yet.")
	case k.Properties.ProvisioningState != "Succeeded":
		return fail(busy, "state "+k.Properties.ProvisioningState)
	}
	w, err := t.one(ctx, typeWorkspace)
	if err != nil {
		return verdict{}, err
	}
	g, err := t.one(ctx, typeGrafana)
	if err != nil {
		return verdict{}, err
	}
	if w == nil || g == nil {
		return verdict{}, errors.New("the workspace or Grafana disappeared")
	}
	to, err := azure.MetricDestinations(ctx, t.Azure, t.Outputs.AKS.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	if !slices.ContainsFunc(to, func(id string) bool { return strings.EqualFold(id, w.ID) }) {
		return fail("The cluster sends its metrics to another workspace, outside this lab. Disable the metrics, and enable them again with the ID of your workspace.", to...)
	}
	dash, err := azure.GetGrafana(ctx, t.Azure, g.ID)
	if err != nil {
		return verdict{}, err
	}
	for _, i := range dash.Properties.Integrations.Workspaces {
		if strings.EqualFold(i.ID, w.ID) {
			return pass("The cluster sends its metrics, and Grafana can show them.", "workspace "+w.Name)
		}
	}
	return fail("The cluster sends its metrics, but Grafana is not linked to the workspace.", "workspace "+w.Name)
}

// monitored passes when the metrics agent reads the application.
func monitored(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	d, err := t.workload(ctx)
	if err != nil {
		return verdict{}, err
	}
	direct, err := kubernetes.PodMonitors(ctx, t.Kube, ns)
	if err != nil {
		return verdict{}, err
	}
	hasPort := slices.ContainsFunc(d.Spec.Template.Spec.Containers, func(c corev1.Container) bool {
		return slices.ContainsFunc(c.Ports, func(port corev1.ContainerPort) bool { return port.Name == p.Name })
	})
	reads := func(all []kubernetes.MonitorEndpoint) bool {
		return hasPort && slices.ContainsFunc(all, func(e kubernetes.MonitorEndpoint) bool {
			return e.Port == p.Name && (e.Path == "" || e.Path == "/metrics")
		})
	}
	last := verdict{Fail, "Nothing tells the metrics agent about the application yet.", []string{"expected a PodMonitor of azmonitoring.coreos.com in namespace " + ns}}
	for _, m := range direct {
		switch {
		case !kubernetes.Selects(&m.Spec.Selector, d.Spec.Template.Labels, ns):
			last = verdict{Fail, "The monitor does not select the Pods of the application.", []string{"PodMonitor " + m.Name}}
		case !reads(m.Spec.PodEndpoints):
			last = verdict{Fail, "The monitor does not read the port with the numbers.", []string{"PodMonitor " + m.Name, "expected port " + p.Name}}
		default:
			return pass("The numbers of the application are collected.", "PodMonitor "+m.Name)
		}
	}
	through, err := kubernetes.ServiceMonitors(ctx, t.Kube, ns)
	if err != nil {
		return verdict{}, err
	}
	services, err := t.Kube.CoreV1().Services(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	for _, m := range through {
		for _, s := range services.Items {
			if kubernetes.Selects(&m.Spec.Selector, s.Labels, ns) && kubernetes.Selects(&metav1.LabelSelector{MatchLabels: s.Spec.Selector}, d.Spec.Template.Labels, ns) &&
				slices.ContainsFunc(s.Spec.Ports, func(port corev1.ServicePort) bool { return port.Name == p.Name }) && reads(m.Spec.ServiceEndpoints) {
				return pass("The numbers of the application are collected.", "ServiceMonitor "+m.Name)
			}
		}
	}
	return last, nil
}

// alertRule passes when Azure watches a metric and raises an alert.
func alertRule(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w, err := t.one(ctx, typeWorkspace)
	if err != nil {
		return verdict{}, err
	}
	if w == nil {
		return verdict{}, errors.New("the workspace disappeared")
	}
	groups, err := azure.OfType(ctx, t.Azure, t.group(), typeRules)
	if err != nil {
		return verdict{}, err
	}
	last := verdict{Fail, "No alert rule watches this number yet.", []string{p.Pattern}}
	for _, r := range groups {
		g, err := azure.GetRuleGroup(ctx, t.Azure, r.ID)
		if err != nil {
			return verdict{}, err
		}
		for _, rule := range g.Properties.Rules {
			if rule.Alert == "" || !strings.Contains(rule.Expression, p.Pattern) {
				continue
			}
			evidence := []string{"alert " + rule.Alert, rule.Expression}
			switch {
			case g.Properties.Enabled != nil && !*g.Properties.Enabled || rule.Enabled != nil && !*rule.Enabled:
				last = verdict{Fail, "The alert rule exists, but it is switched off.", evidence}
			case !slices.ContainsFunc(g.Properties.Scopes, func(id string) bool { return strings.EqualFold(id, w.ID) }):
				last = verdict{Fail, "The alert rule watches another workspace.", evidence}
			case !strings.ContainsAny(rule.Expression, "<>"):
				last = verdict{Fail, "The expression has no limit, so the alert is always on.", evidence}
			default:
				return pass("Azure warns when this goes wrong.", evidence...)
			}
		}
	}
	return last, nil
}

// Assistants

// modelReady passes when a model answers, for people and applications with a role only.
func modelReady(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	r, err := t.one(ctx, typeModels)
	if err != nil {
		return verdict{}, err
	}
	if r == nil {
		return fail("There is no Azure OpenAI resource in the resource group yet.")
	}
	a, err := azure.GetModelAccount(ctx, t.Azure, r.ID)
	if err != nil {
		return verdict{}, err
	}
	models, err := azure.ModelDeployments(ctx, t.Azure, r.ID)
	if err != nil {
		return verdict{}, err
	}
	if len(models) == 0 {
		return fail("The resource exists, but it has no model yet.", "resource "+r.Name)
	}
	for _, m := range models {
		if m.Properties.ProvisioningState != "Succeeded" {
			return fail(busy, "model "+m.Name+", state "+m.Properties.ProvisioningState)
		}
	}
	if p.Pattern != "" {
		special := regexp.MustCompile(p.Pattern)
		var with, without bool
		for _, m := range models {
			if special.MatchString(m.Properties.Model.Name) {
				with = true
			} else {
				without = true
			}
		}
		if !with || !without {
			return fail("Two kinds of models are needed: one that writes, and one that turns text into numbers.", "deployment "+models[0].Name)
		}
	}
	if !a.Properties.DisableLocalAuth {
		return fail("The model still accepts API keys. Anybody who finds one can use it at your cost.", "disableLocalAuth is false")
	}
	return pass("The model is ready and accepts no keys.", "deployment "+models[0].Name, a.Properties.Endpoint)
}

const useModel = "Microsoft.CognitiveServices/accounts/OpenAI/responses/write"

var modelControl = append([]string{"Microsoft.CognitiveServices/accounts/write", "Microsoft.CognitiveServices/accounts/listKeys/action", "Microsoft.CognitiveServices/accounts/delete"}, escalation...)

// modelIdentity passes when one service account can use the model, and nothing else.
func modelIdentity(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	account, err := t.one(ctx, typeModels)
	if err != nil {
		return verdict{}, err
	}
	if account == nil {
		return verdict{}, errors.New("the model disappeared")
	}
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	ids, err := azure.OfType(ctx, t.Azure, t.group(), typeIdentity)
	if err != nil {
		return verdict{}, err
	}
	subject := "system:serviceaccount:" + t.Scenario.Spec.Workload.Namespace + ":" + p.Name
	issuer := strings.TrimSuffix(k.Properties.OIDC.IssuerURL, "/")
	for _, id := range ids {
		creds, err := azure.FederatedCredentials(ctx, t.Azure, id.ID)
		if err != nil {
			return verdict{}, err
		}
		trusts := func(c azure.FederatedCredential) bool {
			return issuer != "" && strings.TrimSuffix(c.Properties.Issuer, "/") == issuer && c.Properties.Subject == subject && slices.Equal(c.Properties.Audiences, []string{tokenAudience})
		}
		if !slices.ContainsFunc(creds, trusts) {
			continue
		}
		if len(creds) > 1 {
			return fail("The identity also trusts something other than this service account.", "identity "+id.Name)
		}
		principal, err := azure.IdentityPrincipal(ctx, t.Azure, id.ID)
		if err != nil {
			return verdict{}, err
		}
		grants, complete, err := t.Azure.EffectiveGrants(ctx, account.ID, principal)
		if err != nil {
			return verdict{}, err
		}
		if !slices.ContainsFunc(grants, func(g azure.Grant) bool { return g.AllowsData(useModel) }) {
			return fail("The service account has an identity, but it may not use the model yet. "+propagation, describe(grants, complete)...)
		}
		for _, g := range grants {
			if allowsAny(g, modelControl) || !safety.InScope(g.Scope, account.ID) {
				return fail("The service account may do more than use this model.", describeGrant(g))
			}
		}
		return pass("The service account may use the model and nothing else.", describe(grants, complete)...)
	}
	return fail("No identity in the resource group trusts the service account yet.", "expected subject "+subject)
}

// jobResult passes when a Job has finished and left the expected result behind.
func jobResult(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	j, err := t.Kube.BatchV1().Jobs(ns).Get(ctx, p.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fail("The Job does not exist yet.", "expected Job "+p.Name+" in namespace "+ns)
	}
	if err != nil {
		return verdict{}, err
	}
	pods, err := t.Kube.CoreV1().Pods(ns).List(ctx, metav1.ListOptions{LabelSelector: "batch.kubernetes.io/job-name=" + p.Name})
	if err != nil {
		return verdict{}, err
	}
	want, message := regexp.MustCompile(p.Pattern), ""
	for _, pod := range pods.Items {
		for _, c := range pod.Status.ContainerStatuses {
			if c.State.Terminated == nil {
				continue
			}
			message = c.State.Terminated.Message
			if j.Status.Succeeded > 0 && c.State.Terminated.ExitCode == 0 && want.MatchString(message) {
				return pass("The Job has done its work.", clip(message))
			}
		}
	}
	switch {
	case j.Status.Succeeded > 0:
		return fail("The Job has finished, but it did not do what was asked.", clip(message))
	case message != "":
		return fail("The Job failed. Its log tells more. Delete it before you try again.", clip(message))
	}
	return fail("The Job has not finished yet.")
}

func clip(s string) string {
	if r := []rune(s); len(r) > 400 {
		return string(r[:400]) + " ..."
	}
	return s
}
