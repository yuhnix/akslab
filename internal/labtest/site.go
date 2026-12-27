// Package labtest simulates deployed sessions for tests: ARM documents, role
// assignments, a management VM and a Kubernetes API with the scenario's real
// manifest. A new Site is in the scenario's starting state.
package labtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/yaml"
	customfake "k8s.io/client-go/dynamic/fake"
	k8s "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/kubernetes/scheme"
	k8stesting "k8s.io/client-go/testing"

	akslab "github.com/yuhnix/akslab"
	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/manifest"
	"github.com/yuhnix/akslab/internal/safety"
	"github.com/yuhnix/akslab/internal/session"
)

// Identifiers of the simulated session.
const (
	Subscription = "00000000-0000-0000-0000-000000000001"
	SessionID    = "abcdefgh23"
	Namespace    = "akslab-app"
	Issuer       = "https://westeurope.oic.prod-aks.azure.com/t/i/"
	APIHost      = "aks-x." + apiZone
	apiZone      = "0a1b.privatelink.westeurope.azmk8s.io"
	FirewallIP   = "10.30.0.4"
	DataIP       = "10.40.0.4"
	Principal    = "00000000-0000-0000-0000-0000000000aa"
	Client       = "00000000-0000-0000-0000-0000000000bb"
)

// Common resource IDs.
var (
	Group     = safety.ResourceGroupID(Subscription, safety.ResourceGroupName(SessionID))
	NodeGroup = safety.ResourceGroupID(Subscription, safety.NodeResourceGroupName(SessionID))
	ClusterID = Group + "/providers/Microsoft.ContainerService/managedClusters/aks"
	VaultID   = Group + "/providers/Microsoft.KeyVault/vaults/kv"
	NSScope   = ClusterID + "/namespaces/" + Namespace
	ZoneID    = NodeGroup + "/providers/Microsoft.Network/privateDnsZones/" + apiZone
	DataZone  = network("privateDnsZones/data.akslab.internal")
	Addresses = network("publicIPAddresses")
	Snapshots = NodeGroup + "/providers/Microsoft.Compute/snapshots"
)

func network(name string) string { return Group + "/providers/Microsoft.Network/" + name }

// VNet returns the ID of a virtual network.
func VNet(name string) string { return network("virtualNetworks/" + name) }

// Object is a JSON object.
type Object = map[string]any

// List is a JSON array.
type List = []any

// Site is one simulated session.
type Site struct {
	T        *testing.T
	Scenario *catalog.Scenario
	Outputs  session.Outputs
	Docs     map[string]any // by lower-case ARM ID
	Grants   []azure.Grant
	VM       string // output of a script on the session VM
	Err      error  // returned by every Azure call
	Kube     *fake.Clientset
	Custom   *customfake.FakeDynamicClient // objects of add-ons
	Secrets  map[string]string
}

var load = sync.OnceValues(func() (*catalog.Catalog, error) { return catalog.Load(akslab.Assets) })

// Catalog returns the embedded scenarios. They are shared: do not change them.
func Catalog(t *testing.T) *catalog.Catalog {
	t.Helper()
	cat, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// New returns a site in the starting state of a scenario.
func New(t *testing.T, id string) *Site {
	t.Helper()
	shared, err := Catalog(t).Get(id)
	if err != nil {
		t.Fatal(err)
	}
	own := *shared // tests shorten timeouts
	own.Spec.Setup.Operations = slices.Clone(own.Spec.Setup.Operations)
	own.Spec.Validation.Checks = slices.Clone(own.Spec.Validation.Checks)
	sc := &own
	s := &Site{T: t, Scenario: sc, Docs: map[string]any{}, Secrets: map[string]string{}, Kube: fake.NewClientset(),
		Custom: customfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), kubernetes.CustomKinds)}
	res := map[string]session.Resource{
		"identity":       {ResourceID: Group + "/providers/Microsoft.ManagedIdentity/userAssignedIdentities/id", Name: "id", PrincipalID: Principal, ClientID: Client},
		"vault":          {ResourceID: VaultID, Name: "kv", URI: "https://kv.vault.azure.net/"},
		"vnet":           {ResourceID: VNet("aks"), Name: "aks"},
		"subnet":         {ResourceID: VNet("aks") + "/subnets/nodes", Name: "nodes"},
		"hubVnet":        {ResourceID: VNet("hub"), Name: "hub"},
		"dataVnet":       {ResourceID: VNet("data"), Name: "data"},
		"dnsZone":        {ResourceID: DataZone, Name: "data.akslab.internal"},
		"firewall":       {ResourceID: network("azureFirewalls/fw"), Name: "fw", PrivateIP: FirewallIP},
		"dataVm":         {ResourceID: Group + "/providers/Microsoft.Compute/virtualMachines/data", Name: "data", PrivateIP: DataIP},
		"dataSubnet":     {ResourceID: VNet("data") + "/subnets/data", Name: "data"},
		"officeSubnet":   {ResourceID: VNet("aks") + "/subnets/office", Name: "office"},
		"securityGroup":  {ResourceID: network("networkSecurityGroups/data"), Name: "data"},
		"firewallPolicy": {ResourceID: network("firewallPolicies/p"), Name: "p"},
		"managementVnet": {ResourceID: VNet("management"), Name: "management"},
		"managementVm":   {ResourceID: Group + "/providers/Microsoft.Compute/virtualMachines/m", Name: "m", PrivateIP: "10.30.0.4"},
	}
	s.Outputs = session.Outputs{
		SessionID: SessionID, SubscriptionID: Subscription, ResourceGroupName: safety.ResourceGroupName(SessionID), NodeResourceGroupName: safety.NodeResourceGroupName(SessionID),
		AKS: session.AKS{ResourceID: ClusterID, Name: "aks", KubeletObjectID: "k"}, Resources: res,
	}
	s.Kube.PrependReactor("create", "subjectaccessreviews", s.review)
	s.azureBaseline()
	if len(sc.Manifests()) > 0 {
		raw, err := manifest.All(sc, s.Outputs, "westeurope")
		if err != nil {
			t.Fatal(err)
		}
		if err := kubernetes.Apply(context.Background(), s.Kube, raw, Namespace); err != nil {
			t.Fatal(err)
		}
		s.Node("system-0", "system", nil)
		// The API server also makes a service account called default.
		_ = s.Kube.Tracker().Add(&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "default", Namespace: Namespace}})
		// The API server fills in the type of a Service.
		services, err := s.Kube.CoreV1().Services(Namespace).List(context.Background(), metav1.ListOptions{})
		s.must(err)
		for _, v := range services.Items {
			if v.Spec.Type == "" {
				v.Spec.Type = corev1.ServiceTypeClusterIP
				_, err := s.Kube.CoreV1().Services(Namespace).Update(context.Background(), &v, metav1.UpdateOptions{})
				s.must(err)
			}
		}
		// The API server gives every namespace a label with its name.
		n, err := s.Kube.CoreV1().Namespaces().Get(context.Background(), Namespace, metav1.GetOptions{})
		s.must(err)
		metav1.SetMetaDataLabel(&n.ObjectMeta, corev1.LabelMetadataName, Namespace)
		_, err = s.Kube.CoreV1().Namespaces().Update(context.Background(), n, metav1.UpdateOptions{})
		s.must(err)
	}
	s.kubernetesBaseline()
	return s
}

// Client connects to the simulated cluster as AKSLab does.
func (s *Site) Client() k8s.Interface { return kubernetes.Client{Interface: s.Kube, Custom: s.Custom} }

// Write creates or replaces the objects of a manifest of any kind, as kubectl does.
func (s *Site) Write(text string) {
	s.T.Helper()
	ctx, decoder := context.Background(), yaml.NewYAMLOrJSONDecoder(strings.NewReader(text), 4096)
	for {
		var o unstructured.Unstructured
		err := decoder.Decode(&o.Object)
		if errors.Is(err, io.EOF) {
			return
		}
		s.must(err)
		kind, _ := meta.UnsafeGuessKindToResource(o.GroupVersionKind())
		if _, custom := kubernetes.CustomKinds[kind]; custom {
			api := s.Custom.Resource(kind).Namespace(o.GetNamespace())
			_ = api.Delete(ctx, o.GetName(), metav1.DeleteOptions{})
			_, err = api.Create(ctx, &o, metav1.CreateOptions{})
			s.must(err)
			continue
		}
		typed, err := scheme.Scheme.New(o.GroupVersionKind())
		s.must(err)
		s.must(runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, typed))
		_ = s.Kube.Tracker().Delete(kind, o.GetNamespace(), o.GetName())
		s.must(s.Kube.Tracker().Create(kind, typed, o.GetNamespace()))
	}
}

// Resource adds a resource to the group of the session, with its properties.
func (s *Site) Resource(kind, name string, properties, more Object) string {
	id := Group + "/providers/" + kind + "/" + name
	s.PutFull(id, properties, more)
	s.Append(Group+"/resources", name, nil)
	list := s.Docs[strings.ToLower(Group+"/resources")].(Object)["value"].(List)
	maps.Copy(list[len(list)-1].(Object), Object{"id": id, "type": kind})
	return id
}

// Pool describes a node pool as ARM returns it.
func Pool(name, mode string, count int, more Object) Object {
	p := Object{"name": name, "mode": mode, "count": count, "provisioningState": "Succeeded", "currentOrchestratorVersion": "1.35.4"}
	maps.Copy(p, more)
	return p
}

// SetPools replaces the node pools of the cluster.
func (s *Site) SetPools(pools ...Object) { s.Cluster()["agentPoolProfiles"] = pools }

// Cluster returns the mutable properties of the cluster.
func (s *Site) Cluster() Object { return s.Properties(ClusterID) }

// PutFull stores an ARM document with fields next to its properties.
func (s *Site) PutFull(id string, properties, more Object) {
	s.Put(id, properties)
	maps.Copy(s.Docs[strings.ToLower(id)].(Object), more)
}

// Properties returns the mutable properties of an ARM document.
func (s *Site) Properties(id string) Object {
	return s.Docs[strings.ToLower(id)].(Object)["properties"].(Object)
}

// Put stores an ARM document.
func (s *Site) Put(id string, properties Object) {
	s.Docs[strings.ToLower(id)] = Object{"id": id, "name": id[strings.LastIndex(id, "/")+1:], "properties": properties}
}

// Append adds an item to an ARM collection.
func (s *Site) Append(collection, name string, properties Object) {
	key := strings.ToLower(collection)
	doc, _ := s.Docs[key].(Object)
	if doc == nil {
		doc = Object{"value": List{}}
		s.Docs[key] = doc
	}
	doc["value"] = append(doc["value"].(List), Object{"id": collection + "/" + name, "name": name, "properties": properties})
}

// Clear empties an ARM collection.
func (s *Site) Clear(collection string) {
	s.Docs[strings.ToLower(collection)] = Object{"value": List{}}
}

func (s *Site) azureBaseline() {
	overlay := Object{"networkPluginMode": "overlay", "outboundType": "loadBalancer"}
	s.Put(ClusterID, Object{
		"provisioningState": "Succeeded", "currentKubernetesVersion": "1.35.4", "fqdn": "aks.hcp.westeurope.azmk8s.io", "disableLocalAccounts": true,
		"aadProfile": Object{"enableAzureRBAC": true}, "oidcIssuerProfile": Object{"issuerURL": Issuer}, "networkProfile": overlay,
		"apiServerAccessProfile": Object{"disableRunCommand": true},
	})
	nodes := s.Outputs.Resources["subnet"].ResourceID
	s.SetPools(Pool("system", "System", 1, Object{"vnetSubnetID": nodes, "maxPods": 250}))
	s.Put(nodes, Object{"addressPrefix": "10.20.0.0/24"})

	switch s.Scenario.Metadata.ID {
	case "aks-033":
		s.Clear(ClusterID + "/providers/Microsoft.KubernetesConfiguration/extensions")
		s.Clear(ClusterID + "/providers/Microsoft.KubernetesConfiguration/fluxConfigurations")
	case "aks-036", "aks-038", "aks-040":
		s.Clear(Group + "/resources")
		s.Clear(ClusterID + "/providers/Microsoft.Insights/dataCollectionRuleAssociations")
	case "aks-014": // nothing exists yet
		s.Docs = map[string]any{}
		s.Clear(Group + "/resources")
	case "aks-003":
		s.SetPools(Pool("system", "System", 1, Object{"nodeTaints": List{"CriticalAddonsOnly=true:NoSchedule"}}))
	case "aks-004":
		s.Put(VaultID, Object{"enableRbacAuthorization": true})
		s.Append(s.Outputs.Resources["identity"].ResourceID+"/federatedIdentityCredentials", "orders-api", Credential("orders", "orders-api"))
	case "aks-005":
		delete(overlay, "networkPluginMode")
		s.Put(nodes, Object{"addressPrefix": "10.20.0.0/26"})
		s.SetPools(Pool("system", "System", 1, Object{"vnetSubnetID": nodes, "maxPods": 30}))
	case "aks-007":
		s.SetPools(Pool("system", "System", 2, nil))
	case "aks-008":
		s.Cluster()["privateFQDN"] = APIHost
		s.Cluster()["fqdn"] = ""
		s.Cluster()["apiServerAccessProfile"] = Object{"enablePrivateCluster": true, "enablePrivateClusterPublicFQDN": false, "disableRunCommand": true}
		s.Docs[strings.ToLower(NodeGroup+"/providers/Microsoft.Network/privateDnsZones")] = Object{"value": List{Object{"id": ZoneID, "name": apiZone}}}
		s.Link(ZoneID, VNet("aks"))
		s.VM = Probe("", "000")
	case "aks-023":
		s.Put(s.Outputs.Resources["dataSubnet"].ResourceID, Object{"addressPrefix": "10.40.0.0/24", "networkSecurityGroup": Object{"id": s.Outputs.Resources["securityGroup"].ResourceID}})
		s.Rules(SecurityRule("cluster-to-orders", 200, "Allow", "Tcp", "10.20.100.0/24", "8080"), SecurityRule("deny-other-traffic", 4000, "Deny", "*", "*", "*"))
	case "aks-024":
		s.Link(DataZone, VNet("aks"))
	case "aks-026":
		s.Put(s.Outputs.Resources["identity"].ResourceID, Object{"principalId": Principal})
		s.Put(s.Outputs.Resources["officeSubnet"].ResourceID, Object{"addressPrefix": "10.20.4.0/24"})
		s.Grants = []azure.Grant{Role("Network Contributor", nodes, "Microsoft.Network/*")}
	case "aks-030":
		s.Clear(Snapshots)
	case "aks-031":
		s.Put(VaultID, Object{"enableRbacAuthorization": true})
		s.Clear(s.Outputs.Resources["identity"].ResourceID + "/federatedIdentityCredentials")
	case "aks-012":
		s.Cluster()["autoUpgradeProfile"] = Object{"upgradeChannel": "none", "nodeOSUpgradeChannel": "None"}
		s.Clear(ClusterID + "/maintenanceConfigurations")
	case "aks-013":
		s.Clear(Addresses)
	case "aks-009":
		overlay["outboundType"] = "userDefinedRouting"
		s.Route(nodes, "default", "0.0.0.0/0", "VirtualAppliance", FirewallIP)
		s.firewallBaseline()
	case "aks-010":
		s.Route(nodes, "data-network", "10.40.0.0/16", "VirtualAppliance", FirewallIP)
		s.Put(s.Outputs.Resources["dataSubnet"].ResourceID, Object{"addressPrefix": "10.40.0.0/24"})
		s.Peer("aks", "hub", true)
		s.Peer("hub", "aks", true)
		s.Clear(VNet("data") + "/virtualNetworkPeerings")
		s.Link(DataZone, VNet("hub"))
		s.firewallBaseline()
	}
}

func (s *Site) firewallBaseline() {
	s.Allow(Object{"name": "aks-fqdn-tag", "ruleType": "ApplicationRule", "sourceAddresses": List{"10.20.0.0/24"}, "fqdnTags": List{"AzureKubernetesService"}})
}

// Credential describes a federated credential for a service account.
func Credential(namespace, account string) Object {
	return Object{"issuer": Issuer, "subject": "system:serviceaccount:" + namespace + ":" + account, "audiences": List{"api://AzureADTokenExchange"}}
}

// Allow adds a firewall rule.
func (s *Site) Allow(rule Object) {
	s.Append(s.Outputs.Resources["firewallPolicy"].ResourceID+"/ruleCollectionGroups", fmt.Sprint(rule["name"]),
		Object{"ruleCollections": List{Object{"action": Object{"type": "Allow"}, "rules": List{rule}}}})
}

// Route adds a user-defined route to a subnet.
func (s *Site) Route(subnet, name, prefix, hop, ip string) {
	table := subnet + "-routes"
	if _, ok := s.Docs[strings.ToLower(table)]; !ok {
		s.Put(table, Object{"routes": List{}})
	}
	if _, ok := s.Docs[strings.ToLower(subnet)]; !ok {
		s.Put(subnet, Object{})
	}
	s.Properties(subnet)["routeTable"] = Object{"id": table}
	p := s.Properties(table)
	p["routes"] = append(p["routes"].(List), Object{"name": name, "properties": Object{"addressPrefix": prefix, "nextHopType": hop, "nextHopIpAddress": ip}})
}

// Peer adds one side of a peering.
func (s *Site) Peer(from, to string, forwarded bool) {
	s.Append(VNet(from)+"/virtualNetworkPeerings", from+"-to-"+to, Object{
		"peeringState": "Connected", "remoteVirtualNetwork": Object{"id": VNet(to)}, "allowForwardedTraffic": forwarded, "allowVirtualNetworkAccess": true})
}

// Link links a private DNS zone to a network.
func (s *Site) Link(zone, vnet string) {
	s.Append(zone+"/virtualNetworkLinks", vnet[strings.LastIndex(vnet, "/")+1:], Object{"virtualNetwork": Object{"id": vnet}, "provisioningState": "Succeeded"})
}

// Probe is the output of the API probe, as VM Run Command wraps it.
func Probe(address, status string) string {
	return "Enable succeeded: \n[stdout]\nakslab-probe address=" + address + " status=" + status + "\n\n[stderr]\n"
}

func (s *Site) kubernetesBaseline() {
	switch s.Scenario.Metadata.ID {
	case "aks-002":
		s.Stuck("FailedScheduling", "0/1 nodes are available: 1 node(s) had volume node affinity conflict.")
	case "aks-003":
		s.Stuck("FailedScheduling", "0/1 nodes are available: 1 node(s) had untolerated taint {CriticalAddonsOnly: true}.")
	case "aks-004":
		s.Stuck("Unhealthy", "Readiness probe failed: sign-in to Entra ID failed: AADSTS700213\n")
	case "aks-005":
		s.Stuck("FailedScheduling", "0/1 nodes are available: 1 Too many pods.")
	case "aks-006":
		s.Stuck("Unhealthy", "Readiness probe failed: deployment refused: HTTP 403\n")
	case "aks-007":
		s.Node("system-1", "system", nil)
		s.Running("system-0", "system-1")
		s.Budget(2, 0)
	case "aks-009":
		s.Stuck("Unhealthy", "Readiness probe failed: cannot reach prices.azure.com: curl exit 35, HTTP 000\n")
	case "aks-010":
		s.Stuck("Unhealthy", "Readiness probe failed: cannot reach the order data: curl exit 6, HTTP 000\n")
	case "aks-011", "aks-012", "aks-013", "aks-020", "aks-026", "aks-027", "aks-028", "aks-029", "aks-032":
		s.Running("system-0", "system-0")
	case "aks-039", "aks-040": // the learner deploys the workload
	case "aks-041":
		s.Stuck("Unhealthy", "Readiness probe failed: the forecast of this week is 58% off, and 12% is allowed\n")
		s.Ready("predictor", 2)
	case "aks-042":
		s.Stuck("Unhealthy", "Readiness probe failed: only 1 of 4 questions lead to the right document\n")
		s.Ready("index", 1)
		s.Ready("assistant", 1)
	case "aks-043":
		s.Running("system-0")
	case "aks-044":
		s.Running("system-0")
		s.Ready("index", 1)
	case "aks-034":
		s.Running("system-0")
	case "aks-035":
		s.Running("system-0")
	case "aks-036":
		s.Running("system-0", "system-0")
	case "aks-037":
		s.Ready("webshop", 2)
	case "aks-038":
		s.Stuck("Failed", "Error: configmap \"shop-settings\" not found")
		s.Ready("mcp", 1)
	case "aks-015":
		s.Stuck("Unhealthy", "Readiness probe failed: cannot fetch the menu: curl exit 7, HTTP 000\n")
		s.Ready("menu", 2)
	case "aks-016":
		s.Stuck("BackOff", "Back-off restarting failed container")
		s.Terminated("OOMKilled", 137)
	case "aks-017":
		s.Refused("pods \"tickets-x\" is forbidden: exceeded quota: team-budget, requested: requests.cpu=250m")
	case "aks-018":
		s.Stuck("Unhealthy", "Readiness probe failed: cannot save new orders: no space left in /data\n")
		s.Bound("orders-data", "pv-orders", "1Gi")
	case "aks-019":
		s.Stuck("Unhealthy", "Readiness probe failed: cannot reach the stock service: curl exit 28, HTTP 000\n")
		s.Ready("stock", 2)
	case "aks-021":
		s.Stuck("Unhealthy", "Readiness probe failed: the cluster refused to list the Pods: curl exit 0, HTTP 403\n")
	case "aks-022":
		s.Stuck("Unhealthy", "Liveness probe failed: no sign of life\n")
	case "aks-023":
		s.Stuck("Unhealthy", "Readiness probe failed: cannot reach the order data: curl exit 28, HTTP 000\n")
	case "aks-024":
		s.Stuck("Unhealthy", "Readiness probe failed: cannot find the database: customers.data.akslab.internal gives ''\n")
	case "aks-025":
		s.Refused("Internal error occurred: failed calling webhook \"pods.image-guard.akslab.internal\": service \"image-guard\" not found")
	case "aks-030":
		s.Running("system-0")
		s.Bound("catalog-data", "pv-catalog", "4Gi")
	case "aks-031":
		s.Running("system-0")
	}
	switch s.Scenario.Metadata.ID {
	case "aks-020":
		s.Scaling(false, "failed to get cpu utilization: missing request for cpu in container app of Pod tickets-x")
	case "aks-026":
		s.ServiceWarning("intranet", "Error syncing load balancer: failed to ensure load balancer: AuthorizationFailed: the client does not have authorization to perform action")
	}
}

func (s *Site) must(err error) {
	s.T.Helper()
	if err != nil {
		s.T.Fatal(err)
	}
}

// Deployment changes the workload.
func (s *Site) Deployment(change func(*appsv1.Deployment)) {
	s.T.Helper()
	api := s.Kube.AppsV1().Deployments(Namespace)
	d, err := api.Get(context.Background(), s.Scenario.Spec.Workload.Deployment, metav1.GetOptions{})
	s.must(err)
	change(d)
	_, err = api.Update(context.Background(), d, metav1.UpdateOptions{})
	s.must(err)
}

// Node adds a node of a pool.
func (s *Site) Node(name, pool string, labels map[string]string) {
	all := map[string]string{kubernetes.PoolLabel: pool}
	maps.Copy(all, labels)
	_, err := s.Kube.CoreV1().Nodes().Create(context.Background(), &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: all}}, metav1.CreateOptions{})
	s.must(err)
}

// Running puts one Ready Pod on each of the given nodes and reports the Deployment
// as complete.
func (s *Site) Running(nodes ...string) {
	s.T.Helper()
	s.pods(len(nodes), func(i int, p *corev1.Pod) {
		p.Spec.NodeName = nodes[i]
		p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
	})
	n := int32(len(nodes)) //nolint:gosec // a handful
	s.Deployment(func(d *appsv1.Deployment) {
		d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: n, ReadyReplicas: n, UpdatedReplicas: n}
	})
}

// Stuck leaves the workload without Ready Pods, with an event as the reason.
func (s *Site) Stuck(reason, message string) {
	s.T.Helper()
	s.pods(1, func(_ int, p *corev1.Pod) {
		e := &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "e", Namespace: Namespace}, InvolvedObject: corev1.ObjectReference{Name: p.Name}, Reason: reason, Message: message}
		_, err := s.Kube.CoreV1().Events(Namespace).Create(context.Background(), e, metav1.CreateOptions{})
		s.must(err)
	})
	s.Deployment(func(d *appsv1.Deployment) { d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation} })
}

func (s *Site) pods(n int, change func(int, *corev1.Pod)) {
	s.T.Helper()
	ctx := context.Background()
	// The fake does not implement DeleteCollection.
	old, err := s.Kube.CoreV1().Pods(Namespace).List(ctx, metav1.ListOptions{})
	s.must(err)
	for _, p := range old.Items {
		s.must(s.Kube.CoreV1().Pods(Namespace).Delete(ctx, p.Name, metav1.DeleteOptions{}))
	}
	events, err := s.Kube.CoreV1().Events(Namespace).List(ctx, metav1.ListOptions{})
	s.must(err)
	for _, e := range events.Items {
		s.must(s.Kube.CoreV1().Events(Namespace).Delete(ctx, e.Name, metav1.DeleteOptions{}))
	}
	for i := range n {
		p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("p%d", i), Namespace: Namespace, Labels: map[string]string{"app.kubernetes.io/name": s.Scenario.Spec.Workload.Deployment}}}
		change(i, p)
		_, err := s.Kube.CoreV1().Pods(Namespace).Create(ctx, p, metav1.CreateOptions{})
		s.must(err)
	}
}

// Ready reports another Deployment as complete.
func (s *Site) Ready(name string, n int32) {
	s.T.Helper()
	api := s.Kube.AppsV1().Deployments(Namespace)
	d, err := api.Get(context.Background(), name, metav1.GetOptions{})
	s.must(err)
	d.Status = appsv1.DeploymentStatus{Replicas: n, ReadyReplicas: n, UpdatedReplicas: n}
	_, err = api.Update(context.Background(), d, metav1.UpdateOptions{})
	s.must(err)
}

// Terminated records how the containers of the workload ended the last time.
func (s *Site) Terminated(reason string, code int32) {
	s.T.Helper()
	pods, err := s.Kube.CoreV1().Pods(Namespace).List(context.Background(), metav1.ListOptions{})
	s.must(err)
	for _, p := range pods.Items {
		p.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: reason, ExitCode: code}}}}
		_, err = s.Kube.CoreV1().Pods(Namespace).Update(context.Background(), &p, metav1.UpdateOptions{})
		s.must(err)
	}
}

// Refused leaves the workload without all its Pods because the API server said no.
func (s *Site) Refused(message string) {
	s.T.Helper()
	s.pods(0, nil)
	s.Deployment(func(d *appsv1.Deployment) {
		d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Conditions: []appsv1.DeploymentCondition{{Type: appsv1.DeploymentReplicaFailure, Status: corev1.ConditionTrue, Message: message}}}
	})
}

// Bound gives a claim an Azure disk.
func (s *Site) Bound(claim, volume, size string) {
	s.T.Helper()
	ctx := context.Background()
	pv := &corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: volume}}
	pv.Spec.CSI = &corev1.CSIPersistentVolumeSource{Driver: "disk.csi.azure.com"}
	_, err := s.Kube.CoreV1().PersistentVolumes().Create(ctx, pv, metav1.CreateOptions{})
	s.must(err)
	api := s.Kube.CoreV1().PersistentVolumeClaims(Namespace)
	c, err := api.Get(ctx, claim, metav1.GetOptions{})
	s.must(err)
	c.Spec.VolumeName = volume
	c.Status = corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound, Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(size)}}
	_, err = api.Update(ctx, c, metav1.UpdateOptions{})
	s.must(err)
}

// Scaling sets what the autoscaler of the workload reports about itself.
func (s *Site) Scaling(active bool, message string) {
	s.T.Helper()
	api := s.Kube.AutoscalingV2().HorizontalPodAutoscalers(Namespace)
	h, err := api.Get(context.Background(), s.Scenario.Spec.Workload.Deployment, metav1.GetOptions{})
	s.must(err)
	status := corev1.ConditionFalse
	if active {
		status = corev1.ConditionTrue
	}
	h.Status.Conditions = []autoscalingv2.HorizontalPodAutoscalerCondition{{Type: autoscalingv2.ScalingActive, Status: status, Message: message}}
	_, err = api.Update(context.Background(), h, metav1.UpdateOptions{})
	s.must(err)
}

// ServiceWarning records a warning on a Service.
func (s *Site) ServiceWarning(service, message string) {
	s.T.Helper()
	e := &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "s", Namespace: Namespace}, InvolvedObject: corev1.ObjectReference{Kind: "Service", Name: service}, Type: corev1.EventTypeWarning, Reason: "SyncLoadBalancerFailed", Message: message}
	_, err := s.Kube.CoreV1().Events(Namespace).Create(context.Background(), e, metav1.CreateOptions{})
	s.must(err)
}

// Address gives a Service an address from the load balancer.
func (s *Site) Address(service, ip string) {
	s.T.Helper()
	api := s.Kube.CoreV1().Services(Namespace)
	v, err := api.Get(context.Background(), service, metav1.GetOptions{})
	s.must(err)
	v.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: ip}}
	_, err = api.Update(context.Background(), v, metav1.UpdateOptions{})
	s.must(err)
}

// SecurityRule describes an inbound rule of a network security group.
func SecurityRule(name string, priority int, access, protocol, source, port string) Object {
	return Object{"name": name, "properties": Object{"priority": priority, "direction": "Inbound", "access": access, "protocol": protocol,
		"sourceAddressPrefix": source, "destinationAddressPrefix": "*", "destinationPortRange": port}}
}

// Rules replaces the rules of the network security group.
func (s *Site) Rules(rules ...Object) {
	s.Put(s.Outputs.Resources["securityGroup"].ResourceID, Object{"securityRules": rules})
}

// review answers whether a service account may do something, from the roles and
// bindings in the simulated cluster. It reads the store itself, because the client is
// locked while it handles a request.
func (s *Site) review(action k8stesting.Action) (bool, runtime.Object, error) {
	r := action.(k8stesting.CreateAction).GetObject().(*authorizationv1.SubjectAccessReview).DeepCopy()
	a, group := r.Spec.ResourceAttributes, rbacv1.SchemeGroupVersion
	account := strings.TrimPrefix(r.Spec.User, "system:serviceaccount:"+Namespace+":")
	allow := func(ref rbacv1.RoleRef, subjects []rbacv1.Subject, namespace string) {
		var rules []rbacv1.PolicyRule
		if ref.Kind == "Role" {
			if o, err := s.Kube.Tracker().Get(group.WithResource("roles"), namespace, ref.Name); err == nil {
				rules = o.(*rbacv1.Role).Rules
			}
		} else if o, err := s.Kube.Tracker().Get(group.WithResource("clusterroles"), "", ref.Name); err == nil {
			rules = o.(*rbacv1.ClusterRole).Rules
		}
		named := slices.ContainsFunc(subjects, func(sub rbacv1.Subject) bool { return sub.Kind == "ServiceAccount" && sub.Name == account })
		r.Status.Allowed = r.Status.Allowed || named && slices.ContainsFunc(rules, func(rule rbacv1.PolicyRule) bool {
			resource := a.Resource
			if a.Subresource != "" {
				resource += "/" + a.Subresource
			}
			return (slices.Contains(rule.Resources, resource) || slices.Contains(rule.Resources, "*")) &&
				(len(rule.ResourceNames) == 0 || slices.Contains(rule.ResourceNames, a.Name)) && (slices.Contains(rule.Verbs, a.Verb) || slices.Contains(rule.Verbs, "*"))
		})
	}
	everywhere, err := s.Kube.Tracker().List(group.WithResource("clusterrolebindings"), group.WithKind("ClusterRoleBinding"), "")
	if err != nil {
		return true, nil, err
	}
	for _, b := range everywhere.(*rbacv1.ClusterRoleBindingList).Items {
		allow(b.RoleRef, b.Subjects, "")
	}
	if a.Namespace == "" {
		return true, r, nil
	}
	local, err := s.Kube.Tracker().List(group.WithResource("rolebindings"), group.WithKind("RoleBinding"), a.Namespace)
	if err != nil {
		return true, nil, err
	}
	for _, b := range local.(*rbacv1.RoleBindingList).Items {
		allow(b.RoleRef, b.Subjects, a.Namespace)
	}
	return true, r, nil
}

// Budget sets what the disruption controller reports.
func (s *Site) Budget(desired, allowed int32) {
	s.T.Helper()
	api := s.Kube.PolicyV1().PodDisruptionBudgets(Namespace)
	b, err := api.Get(context.Background(), s.Scenario.Spec.Workload.Deployment, metav1.GetOptions{})
	s.must(err)
	b.Status = policyv1.PodDisruptionBudgetStatus{CurrentHealthy: 2, DesiredHealthy: desired, DisruptionsAllowed: allowed}
	_, err = api.Update(context.Background(), b, metav1.UpdateOptions{})
	s.must(err)
}

// Role returns a grant of control-plane actions.
func Role(name, scope string, actions ...string) azure.Grant {
	return azure.Grant{RoleName: name, Scope: scope, Permissions: []azure.Permissions{{Actions: actions}}}
}

// DataRole returns a grant of data-plane actions.
func DataRole(name, scope string, actions ...string) azure.Grant {
	return azure.Grant{RoleName: name, Scope: scope, Permissions: []azure.Permissions{{DataActions: actions}}}
}

// Read implements azure.Reader.
func (s *Site) Read(_ context.Context, path, _ string, out any) error {
	if s.Err != nil {
		return s.Err
	}
	doc, ok := s.Docs[strings.ToLower(path)]
	if !ok {
		return &azure.Error{Status: 404, Code: "NotFound", Message: path}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// RunShell implements azure.ScriptRunner.
func (s *Site) RunShell(context.Context, string, string) (string, error) { return s.VM, s.Err }

// EffectiveGrants returns the grants at or above a scope, as Azure does.
func (s *Site) EffectiveGrants(_ context.Context, scope, principal string) ([]azure.Grant, bool, error) {
	if principal != Principal {
		return nil, true, s.Err
	}
	var out []azure.Grant
	for _, g := range s.Grants {
		if safety.InScope(scope, g.Scope) {
			out = append(out, g)
		}
	}
	return out, true, s.Err
}

// PutVaultSecret records a secret.
func (s *Site) PutVaultSecret(_ context.Context, vault, name, value string) error {
	s.Secrets[vault+"/"+name] = value
	return s.Err
}

var errNoRegistry = errors.New("this scenario has no registry")

// GetRegistry is not available.
func (s *Site) GetRegistry(context.Context, string) (*azure.Registry, error) {
	return nil, errNoRegistry
}

// ListRegistryTokens is not available.
func (s *Site) ListRegistryTokens(context.Context, string) ([]string, error) {
	return nil, errNoRegistry
}

// ImportImage is not available.
func (s *Site) ImportImage(context.Context, string, string, string, string) error {
	return errNoRegistry
}

// VerifyImage is not available.
func (s *Site) VerifyImage(context.Context, string, string, string) error { return errNoRegistry }
