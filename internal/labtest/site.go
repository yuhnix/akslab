// Package labtest simulates deployed sessions for tests: ARM documents, role
// assignments, a management VM and a Kubernetes API with the scenario's real
// manifest. A new Site is in the scenario's starting state.
package labtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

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
	s := &Site{T: t, Scenario: sc, Docs: map[string]any{}, Secrets: map[string]string{}, Kube: fake.NewClientset()}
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
		"firewallPolicy": {ResourceID: network("firewallPolicies/p"), Name: "p"},
		"managementVnet": {ResourceID: VNet("management"), Name: "management"},
		"managementVm":   {ResourceID: Group + "/providers/Microsoft.Compute/virtualMachines/m", Name: "m", PrivateIP: "10.30.0.4"},
	}
	s.Outputs = session.Outputs{
		SessionID: SessionID, SubscriptionID: Subscription, ResourceGroupName: safety.ResourceGroupName(SessionID), NodeResourceGroupName: safety.NodeResourceGroupName(SessionID),
		AKS: session.AKS{ResourceID: ClusterID, Name: "aks", KubeletObjectID: "k"}, Resources: res,
	}
	s.azureBaseline()
	if file := sc.ManifestFile(); file != "" {
		raw, err := manifest.Render(sc, s.Outputs, "westeurope", file, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := kubernetes.Apply(context.Background(), s.Kube, raw, Namespace); err != nil {
			t.Fatal(err)
		}
		s.Node("system-0", "system", nil)
	}
	s.kubernetesBaseline()
	return s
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
	case "aks-011", "aks-012", "aks-013":
		s.Running("system-0", "system-0")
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
