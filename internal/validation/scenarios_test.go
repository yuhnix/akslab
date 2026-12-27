package validation

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	k8stesting "k8s.io/client-go/testing"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/labtest"
)

type (
	object = labtest.Object
	list   = labtest.List
	site   = labtest.Site
)

// change is something a learner did.
type change func(t *testing.T, s *site)

func then(steps ...change) change {
	return func(t *testing.T, s *site) {
		for _, step := range steps {
			step(t, s)
		}
	}
}

// exercise describes what a scenario must accept and refuse.
type exercise struct {
	untouched []string            // checks that already pass at the start
	repairs   map[string]change   // from the starting state to a full score
	shortcuts map[string]shortcut // applied to the "reference" repair
}

type shortcut struct {
	do    change
	fails []string // exactly these checks must fail
}

func cluster(key string, value any) change {
	return func(_ *testing.T, s *site) { s.Cluster()[key] = value }
}

func grant(name, scope string, data ...string) change {
	return func(_ *testing.T, s *site) { s.Grants = append(s.Grants, labtest.DataRole(name, scope, data...)) }
}

func running(nodes ...string) change {
	return func(_ *testing.T, s *site) { s.Running(nodes...) }
}

func deployment(f func(*appsv1.Deployment)) change {
	return func(_ *testing.T, s *site) { s.Deployment(f) }
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// disk gives the claim of AKS-002 a storage class and a bound volume.
func disk(class, driver string, mode storagev1.VolumeBindingMode) change {
	return func(t *testing.T, s *site) {
		ctx := context.Background()
		_, err := s.Kube.StorageV1().StorageClasses().Create(ctx, &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: class}, VolumeBindingMode: &mode}, metav1.CreateOptions{})
		ok(t, err)
		pv := &corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "pv-" + class}}
		pv.Spec.CSI = &corev1.CSIPersistentVolumeSource{Driver: driver}
		_, err = s.Kube.CoreV1().PersistentVolumes().Create(ctx, pv, metav1.CreateOptions{})
		ok(t, err)
		claims := s.Kube.CoreV1().PersistentVolumeClaims(ns)
		c, err := claims.Get(ctx, "ledger-data", metav1.GetOptions{})
		ok(t, err)
		c.Spec.StorageClassName, c.Spec.VolumeName = &class, pv.Name
		c.Status = corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound, Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("4Gi")}}
		_, err = claims.Update(ctx, c, metav1.UpdateOptions{})
		ok(t, err)
	}
}

func appsPool(changes object) change {
	return func(_ *testing.T, s *site) {
		p := labtest.Pool("apps", "User", 2, object{"nodeLabels": object{"workload": "apps"}, "nodeTaints": list{"workload=apps:NoSchedule"}, "enableAutoScaling": true, "minCount": 1, "maxCount": 2})
		maps.Copy(p, changes)
		s.SetPools(labtest.Pool("system", "System", 1, object{"nodeTaints": list{"CriticalAddonsOnly=true:NoSchedule"}}), p)
	}
}

func appsNodes(_ *testing.T, s *site) {
	for _, n := range []string{"apps-0", "apps-1"} {
		s.Node(n, "apps", map[string]string{"workload": "apps"})
	}
	s.Running("apps-0", "apps-1")
}

func federate(namespace, account string) change {
	return func(_ *testing.T, s *site) {
		s.Append(s.Outputs.Resources["identity"].ResourceID+"/federatedIdentityCredentials", namespace, labtest.Credential(namespace, account))
	}
}

func refederate(t *testing.T, s *site) {
	s.Clear(s.Outputs.Resources["identity"].ResourceID + "/federatedIdentityCredentials")
	federate(ns, "orders-api")(t, s)
}

const readSecret = "Microsoft.KeyVault/vaults/secrets/getSecret/action"

// secondPool adds a pool in a subnet of its own, with some replicas on it.
func secondPool(prefix string, maxPods int) change {
	return func(_ *testing.T, s *site) {
		subnet := labtest.VNet("aks") + "/subnets/apps"
		s.Put(subnet, object{"addressPrefix": prefix})
		pools := s.Cluster()["agentPoolProfiles"].([]object)
		s.SetPools(pools[0], labtest.Pool("apps", "User", 1, object{"vnetSubnetID": subnet, "maxPods": maxPods}))
		s.Node("apps-0", "apps", nil)
		s.Running(append(slices.Repeat([]string{"system-0"}, 12), slices.Repeat([]string{"apps-0"}, 12)...)...)
	}
}

const (
	deploy = "Microsoft.ContainerService/managedClusters/apps/deployments/write"
	bind   = "Microsoft.ContainerService/managedClusters/rbac.authorization.k8s.io/rolebindings/write"
)

func upgrade(control, pool string) change {
	return func(_ *testing.T, s *site) {
		s.Cluster()["currentKubernetesVersion"] = control
		s.SetPools(labtest.Pool("system", "System", 2, object{"currentOrchestratorVersion": pool}))
	}
}

func budget(desired, allowed int32) change {
	return func(_ *testing.T, s *site) { s.Budget(desired, allowed) }
}

func link(zone, vnet string) change {
	return func(_ *testing.T, s *site) { s.Link(zone, labtest.VNet(vnet)) }
}

func vmSees(address, status string) change {
	return func(_ *testing.T, s *site) { s.VM = labtest.Probe(address, status) }
}

func allow(rule object) change { return func(_ *testing.T, s *site) { s.Allow(rule) } }

func with(rule object, key string, value any) object {
	out := maps.Clone(rule)
	out["name"], out[key] = "extra", value
	return out
}

func route(subnet, name, prefix, hop, ip string) change {
	return func(_ *testing.T, s *site) { s.Route(s.Outputs.Resources[subnet].ResourceID, name, prefix, hop, ip) }
}

func peer(from, to string, forwarded bool) change {
	return func(_ *testing.T, s *site) { s.Peer(from, to, forwarded) }
}

func noRoutes(subnet string) change {
	return func(_ *testing.T, s *site) {
		s.Properties(s.Outputs.Resources[subnet].ResourceID + "-routes")["routes"] = list{}
	}
}

func binding(t *testing.T, s *site) {
	b := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "release", Namespace: ns}, Subjects: []rbacv1.Subject{{Kind: "User", Name: labtest.Principal}}}
	_, err := s.Kube.RbacV1().RoleBindings(ns).Create(context.Background(), b, metav1.CreateOptions{})
	ok(t, err)
}

func storedSecret(t *testing.T, s *site) {
	_, err := s.Kube.CoreV1().Secrets(ns).Create(context.Background(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: ns}}, metav1.CreateOptions{})
	ok(t, err)
}

// share creates a volume and puts it behind the folder of AKS-011.
func share(class, driver string, mode corev1.PersistentVolumeAccessMode, policy corev1.PersistentVolumeReclaimPolicy, size string) change {
	return func(t *testing.T, s *site) {
		ctx := context.Background()
		pv := &corev1.PersistentVolume{ObjectMeta: metav1.ObjectMeta{Name: "pv-" + class}}
		pv.Spec.CSI, pv.Spec.PersistentVolumeReclaimPolicy = &corev1.CSIPersistentVolumeSource{Driver: driver}, policy
		_, err := s.Kube.CoreV1().PersistentVolumes().Create(ctx, pv, metav1.CreateOptions{})
		ok(t, err)
		c := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: class, Namespace: ns}}
		c.Spec.AccessModes, c.Spec.VolumeName = []corev1.PersistentVolumeAccessMode{mode}, pv.Name
		c.Status = corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound, Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(size)}}
		_, err = s.Kube.CoreV1().PersistentVolumeClaims(ns).Create(ctx, c, metav1.CreateOptions{})
		ok(t, err)
		folder(corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: class}})(t, s)
	}
}

func folder(source corev1.VolumeSource) change {
	return deployment(func(d *appsv1.Deployment) {
		for i, v := range d.Spec.Template.Spec.Volumes {
			if v.Name == "data" {
				d.Spec.Template.Spec.Volumes[i].VolumeSource = source
			}
		}
	})
}

func channels(cluster, node string) change {
	return func(_ *testing.T, s *site) {
		s.Cluster()["autoUpgradeProfile"] = object{"upgradeChannel": cluster, "nodeOSUpgradeChannel": node}
	}
}

const forCluster, forNodes = "aksManagedAutoUpgradeSchedule", "aksManagedNodeOSUpgradeSchedule"

// window replaces one maintenance schedule.
func window(name string, schedule object, start, offset string, hours int) change {
	return func(_ *testing.T, s *site) {
		collection := labtest.ClusterID + "/maintenanceConfigurations"
		doc := s.Docs[strings.ToLower(collection)].(object)
		doc["value"] = slices.DeleteFunc(doc["value"].(list), func(v any) bool { return v.(object)["name"] == name })
		s.Append(collection, name, object{"maintenanceWindow": object{"schedule": schedule, "startTime": start, "utcOffset": offset, "durationHours": hours}})
	}
}

func weekly(day string, interval int) object {
	return object{"weekly": object{"dayOfWeek": day, "intervalWeeks": interval}}
}

func protect(t *testing.T, s *site) {
	b := &policyv1.PodDisruptionBudget{ObjectMeta: metav1.ObjectMeta{Name: "bookings", Namespace: ns}}
	b.Spec.Selector = &metav1.LabelSelector{MatchLabels: map[string]string{"app.kubernetes.io/name": "bookings"}}
	_, err := s.Kube.PolicyV1().PodDisruptionBudgets(ns).Create(context.Background(), b, metav1.CreateOptions{})
	ok(t, err)
	s.Budget(1, 1)
}

// owned creates a public address in the customer's resource group.
func owned(address, allocation string) change {
	return func(_ *testing.T, s *site) {
		s.Clear(labtest.Addresses)
		s.Append(labtest.Addresses, "pip", object{"ipAddress": address, "publicIPAllocationMethod": allocation})
	}
}

// publish creates or replaces a load balancer for the application of AKS-013.
func publish(name, address string, edit func(*corev1.Service), ranges ...string) change {
	return func(t *testing.T, s *site) {
		ctx, api := context.Background(), s.Kube.CoreV1().Services(ns)
		_ = api.Delete(ctx, name, metav1.DeleteOptions{})
		v := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Annotations: map[string]string{}}}
		v.Spec = corev1.ServiceSpec{Type: corev1.ServiceTypeLoadBalancer, LoadBalancerSourceRanges: ranges, Selector: map[string]string{"app.kubernetes.io/name": "price-feed"},
			Ports: []corev1.ServicePort{{Port: 80, TargetPort: intstr.FromString("http")}}}
		if address != "" {
			v.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: address}}
		}
		if edit != nil {
			edit(v)
		}
		_, err := api.Create(ctx, v, metav1.CreateOptions{})
		ok(t, err)
	}
}

const nodeSize = "Standard_D4as_v5"

func subnet(prefix string) change {
	return func(_ *testing.T, s *site) {
		s.Put(s.Outputs.Resources["subnet"].ResourceID, object{"addressPrefix": prefix})
	}
}

func joinRole(scope string) change {
	return func(_ *testing.T, s *site) {
		s.Put(s.Outputs.Resources["identity"].ResourceID, object{"principalId": labtest.Principal})
		s.Grants = []azure.Grant{labtest.Role("Network Contributor", scope, "Microsoft.Network/*")}
	}
}

// ordered creates the cluster as the steps of AKS-014 describe it.
func ordered(edit func(properties, pool object)) change {
	return func(_ *testing.T, s *site) {
		pool := labtest.Pool("nodepool1", "System", 1, object{"vnetSubnetID": s.Outputs.Resources["subnet"].ResourceID, "vmSize": nodeSize})
		p := object{
			"provisioningState": "Succeeded", "nodeResourceGroup": s.Outputs.NodeResourceGroupName, "disableLocalAccounts": true,
			"aadProfile": object{"enableAzureRBAC": true}, "networkProfile": object{"networkPluginMode": "overlay"},
			"apiServerAccessProfile": object{"authorizedIPRanges": list{"198.51.100.7/32"}}, "agentPoolProfiles": list{pool},
		}
		if edit != nil {
			edit(p, pool)
		}
		s.PutFull(labtest.ClusterID, p, object{"sku": object{"tier": "Free"}, "identity": object{"userAssignedIdentities": object{strings.ToUpper(s.Outputs.Resources["identity"].ResourceID): object{}}}})
	}
}

func readyNode(t *testing.T, s *site) {
	n := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "n"}}
	n.Status.Conditions = []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}}
	_, err := s.Kube.CoreV1().Nodes().Create(context.Background(), n, metav1.CreateOptions{})
	ok(t, err)
}

// documented applies the manifests of a step exactly as the learner copies them.
func documented(title string) change {
	return func(t *testing.T, s *site) {
		steps, err := s.Scenario.Steps()
		ok(t, err)
		i := slices.IndexFunc(steps, func(st catalog.Step) bool { return st.Title == title })
		_, rest, _ := strings.Cut(steps[i].Commands, "EOF")
		text, _, found := strings.Cut(rest[strings.Index(rest, "\n")+1:], "\nEOF")
		if !found {
			t.Fatalf("step %q has no manifest", title)
		}
		ok(t, kubernetes.Apply(context.Background(), s.Kube, []byte(strings.ReplaceAll(text, "$AUTHORIZED_IP_RANGES", "198.51.100.7/32,198.51.100.8/32")), ns))
	}
}

func service(edit func(*corev1.Service)) change {
	return func(t *testing.T, s *site) {
		api := s.Kube.CoreV1().Services(ns)
		v, err := api.Get(context.Background(), "webshop", metav1.GetOptions{})
		ok(t, err)
		edit(v)
		_, err = api.Update(context.Background(), v, metav1.UpdateOptions{})
		ok(t, err)
	}
}

func assigned(v *corev1.Service) {
	v.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "20.1.2.3"}}
}

func readyReplicas(n int32) change {
	return deployment(func(d *appsv1.Deployment) { d.Status = appsv1.DeploymentStatus{ReadyReplicas: n} })
}

func exercises() map[string]exercise {
	container := func(edit func(*corev1.Container)) change {
		return deployment(func(d *appsv1.Deployment) { edit(&d.Spec.Template.Spec.Containers[0]) })
	}
	properties := func(edit func(p object)) change { return ordered(func(p, _ object) { edit(p) }) }
	inPool := func(key string, value any) change { return ordered(func(_, pool object) { pool[key] = value }) }
	const partner, address = "203.0.113.0/24", "20.1.2.3"
	const rwx, retain = corev1.ReadWriteMany, corev1.PersistentVolumeReclaimRetain
	sunday := weekly("Sunday", 1)
	const wait, now = storagev1.VolumeBindingWaitForFirstConsumer, storagev1.VolumeBindingImmediate
	https := list{object{"protocolType": "Https", "port": 443}}
	prices := object{"name": "prices", "ruleType": "ApplicationRule", "sourceAddresses": list{"10.20.0.0/24"}, "targetFqdns": list{"prices.azure.com"}, "protocols": https}
	orders := object{"name": "orders", "ruleType": "NetworkRule", "sourceAddresses": list{"10.20.0.0/24"}, "destinationAddresses": list{"10.40.0.0/24"}, "destinationPorts": list{"8080"}, "ipProtocols": list{"TCP"}}
	const appliance = "VirtualAppliance"
	hub := func(home, dest string) change {
		return then(link(labtest.DataZone, "aks"), peer("hub", "data", true), peer("data", "hub", true),
			route("dataSubnet", "home", home, appliance, labtest.FirewallIP), allow(with(orders, "destinationAddresses", list{dest})), running("system-0"))
	}
	all := map[string]exercise{
		"aks-014": {
			repairs: map[string]change{
				"reference": then(subnet("10.20.0.0/24"), joinRole(labtest.VNet("aks")), ordered(nil), readyNode,
					documented("Run the web shop"), readyReplicas(2), documented("Put it online"), service(assigned)),
				"role on the subnet only": then(subnet("10.20.8.0/22"), joinRole(labtest.VNet("aks")+"/subnets/nodes"), ordered(nil), readyNode,
					documented("Run the web shop"), readyReplicas(2), documented("Put it online"), service(assigned)),
			},
			shortcuts: map[string]shortcut{
				"range of Services":   {subnet("10.0.1.0/24"), []string{"network"}},
				"other range":         {subnet("10.21.0.0/24"), []string{"network"}},
				"tiny subnet":         {subnet("10.20.0.0/28"), []string{"network"}},
				"role on the group":   {joinRole(labtest.Group), []string{"identity"}},
				"no role":             {func(_ *testing.T, s *site) { s.Grants = nil }, []string{"identity"}},
				"still creating":      {properties(func(p object) { p["provisioningState"] = "Creating" }), []string{"cluster"}},
				"failed":              {properties(func(p object) { p["provisioningState"] = "Failed" }), []string{"cluster"}},
				"own node group name": {properties(func(p object) { p["nodeResourceGroup"] = "MC_x" }), []string{"cluster"}},
				"no overlay":          {properties(func(p object) { p["networkProfile"] = object{} }), []string{"cluster"}},
				"local accounts":      {properties(func(p object) { p["disableLocalAccounts"] = false }), []string{"cluster"}},
				"no Azure roles":      {properties(func(p object) { p["aadProfile"] = object{} }), []string{"cluster"}},
				"API for everyone":    {properties(func(p object) { p["apiServerAccessProfile"] = object{} }), []string{"cluster"}},
				"three nodes":         {inPool("count", 3), []string{"cluster"}},
				"autoscaler":          {inPool("maxCount", 5), []string{"cluster"}},
				"larger machine":      {inPool("vmSize", "Standard_D16as_v5"), []string{"cluster"}},
				"other network":       {inPool("vnetSubnetID", ""), []string{"cluster"}},
				"paid tier": {func(_ *testing.T, s *site) {
					s.Docs[strings.ToLower(labtest.ClusterID)].(object)["sku"] = object{"tier": "Standard"}
				}, []string{"cluster"}},
				"other identity": {func(_ *testing.T, s *site) {
					s.Docs[strings.ToLower(labtest.ClusterID)].(object)["identity"] = object{}
				}, []string{"cluster"}},
				"node lost": {func(t *testing.T, s *site) {
					ok(t, s.Kube.CoreV1().Nodes().Delete(context.Background(), "n", metav1.DeleteOptions{}))
				}, []string{"access"}},
				"one replica":  {deployment(func(d *appsv1.Deployment) { *d.Spec.Replicas = 1 }), []string{"application"}},
				"not ready":    {readyReplicas(1), []string{"application"}},
				"other image":  {container(func(c *corev1.Container) { c.Image = "nginx:latest" }), []string{"application"}},
				"no probe":     {container(func(c *corev1.Container) { c.ReadinessProbe = nil }), []string{"application"}},
				"no requests":  {container(func(c *corev1.Container) { c.Resources.Requests = nil }), []string{"application"}},
				"open to all":  {service(func(v *corev1.Service) { v.Spec.LoadBalancerSourceRanges = nil }), []string{"online"}},
				"internal":     {service(func(v *corev1.Service) { v.Spec.Type = corev1.ServiceTypeClusterIP }), []string{"online"}},
				"no address":   {service(func(v *corev1.Service) { v.Status.LoadBalancer.Ingress = nil }), []string{"online"}},
				"other target": {service(func(v *corev1.Service) { v.Spec.Selector = map[string]string{"app": "x"} }), []string{"online"}},
			},
		},
		"aks-002": {
			repairs: map[string]change{
				"reference": then(disk("managed-csi", "disk.csi.azure.com", wait), running("system-0")),
				"own class": then(disk("own", "disk.csi.azure.com", wait), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"immediate class": {disk("other", "disk.csi.azure.com", now), []string{"volume-topology"}},
				"file share":      {disk("files", "file.csi.azure.com", wait), []string{"volume-bound"}},
				"emptyDir": {deployment(func(d *appsv1.Deployment) {
					for i, v := range d.Spec.Template.Spec.Volumes {
						if v.PersistentVolumeClaim != nil {
							d.Spec.Template.Spec.Volumes[i].VolumeSource = corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}
						}
					}
				}), []string{"volume-bound", "volume-topology", "application-ready"}},
			},
		},
		"aks-003": {
			untouched: []string{"system-pool"},
			repairs:   map[string]change{"reference": then(appsPool(nil), appsNodes)},
			shortcuts: map[string]shortcut{
				"no taint":             {appsPool(object{"nodeTaints": list{}}), []string{"user-pool"}},
				"no label":             {appsPool(object{"nodeLabels": object{}}), []string{"user-pool"}},
				"fixed size":           {appsPool(object{"enableAutoScaling": false}), []string{"user-pool"}},
				"larger range":         {appsPool(object{"maxCount": 5}), []string{"user-pool"}},
				"system pool":          {appsPool(object{"mode": "System"}), []string{"user-pool", "system-pool"}},
				"replicas on one node": {running("apps-0", "apps-0"), []string{"placement"}},
				"tolerate the system":  {running("apps-0", "system-0"), []string{"placement"}},
				"one replica": {deployment(func(d *appsv1.Deployment) {
					one := int32(1)
					d.Spec.Replicas = &one
				}), []string{"application-ready"}},
			},
		},
		"aks-004": {
			untouched: []string{"no-stored-secrets"},
			repairs: map[string]change{
				"reference":    then(refederate, grant("Key Vault Secrets User", labtest.VaultID, readSecret), running("system-0")),
				"secret scope": then(refederate, grant("Key Vault Secrets User", labtest.VaultID+"/secrets/orders-db-password", readSecret), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"old credential kept": {federate("orders", "orders-api"), []string{"federation"}},
				"administrator":       {grant("Key Vault Administrator", labtest.VaultID, "Microsoft.KeyVault/vaults/*"), []string{"vault-access"}},
				"whole group":         {grant("Key Vault Secrets User", labtest.Group, readSecret), []string{"vault-access"}},
				"owner": {func(_ *testing.T, s *site) {
					s.Grants = append(s.Grants, labtest.Role("Owner", labtest.Group, "*"))
				}, []string{"vault-access"}},
				"access policies": {func(_ *testing.T, s *site) {
					s.Properties(labtest.VaultID)["enableRbacAuthorization"] = false
				}, []string{"vault-access"}},
				"stored copy": {storedSecret, []string{"no-stored-secrets"}},
				"password in environment": {deployment(func(d *appsv1.Deployment) {
					c := &d.Spec.Template.Spec.Containers[0]
					c.Env = append(c.Env, corev1.EnvVar{Name: "PASSWORD", Value: "x"})
				}), []string{"application-ready"}},
			},
		},
		"aks-005": {
			untouched: []string{"cluster-healthy"},
			repairs: map[string]change{
				"reference": secondPool("10.20.4.0/22", 30),
				"overlay": then(cluster("networkProfile", object{"networkPluginMode": "overlay", "outboundType": "loadBalancer"}),
					running(slices.Repeat([]string{"system-0"}, 24)...)),
			},
			shortcuts: map[string]shortcut{
				"another full subnet": {func(t *testing.T, s *site) {
					s.Properties(labtest.VNet("aks") + "/subnets/apps")["addressPrefix"] = "10.20.4.0/26"
				}, []string{"headroom"}},
				"fewer replicas": {deployment(func(d *appsv1.Deployment) {
					n := int32(10)
					d.Spec.Replicas = &n
				}), []string{"application-ready"}},
				"failed pool": {func(_ *testing.T, s *site) {
					s.Cluster()["agentPoolProfiles"].([]object)[1]["provisioningState"] = "Failed"
				}, []string{"cluster-healthy"}},
			},
		},
		"aks-006": {
			untouched: []string{"entra-only"},
			repairs: map[string]change{
				"reference":   then(grant("Azure Kubernetes Service RBAC Writer", labtest.NSScope, "Microsoft.ContainerService/managedClusters/apps/deployments/*"), running("system-0")),
				"custom role": then(grant("Deployer", labtest.NSScope, deploy), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"whole cluster":   {grant("Azure Kubernetes Service RBAC Writer", labtest.ClusterID, deploy), []string{"namespace-access"}},
				"namespace admin": {grant("Azure Kubernetes Service RBAC Admin", labtest.NSScope, deploy, bind), []string{"namespace-access"}},
				"contributor": {func(_ *testing.T, s *site) {
					s.Grants = append(s.Grants, labtest.Role("Contributor", labtest.Group, "*"))
				}, []string{"namespace-access"}},
				"role binding":   {binding, []string{"entra-only"}},
				"local accounts": {cluster("disableLocalAccounts", false), []string{"entra-only"}},
				"no Azure RBAC":  {cluster("aadProfile", object{"enableAzureRBAC": false}), []string{"entra-only"}},
			},
		},
		"aks-007": {
			untouched: []string{"cluster-healthy", "application-ready"},
			repairs: map[string]change{
				"reference": then(budget(1, 1), upgrade("1.36.1", "1.36.1")),
				"three replicas": then(upgrade("1.36.1", "1.36.1"), deployment(func(d *appsv1.Deployment) {
					n := int32(3)
					d.Spec.Replicas = &n
				}), running("system-0", "system-1", "system-1"), budget(2, 1)),
			},
			shortcuts: map[string]shortcut{
				"control plane only": {upgrade("1.36.1", "1.35.4"), []string{"upgraded"}},
				"patch only":         {upgrade("1.35.9", "1.35.9"), []string{"upgraded"}},
				"failed upgrade":     {cluster("provisioningState", "Failed"), []string{"cluster-healthy"}},
				"budget of zero":     {budget(0, 2), []string{"disruption-budget"}},
				"budget unchanged":   {budget(2, 0), []string{"disruption-budget"}},
				"budget deleted": {func(t *testing.T, s *site) {
					ok(t, s.Kube.PolicyV1().PodDisruptionBudgets(ns).Delete(context.Background(), "storefront", metav1.DeleteOptions{}))
				}, []string{"disruption-budget"}},
			},
		},
		"aks-008": {
			untouched: []string{"still-private"},
			repairs:   map[string]change{"reference": then(link(labtest.ZoneID, "management"), vmSees("10.20.0.4", "401"))},
			shortcuts: map[string]shortcut{
				"hosts file": {func(t *testing.T, s *site) {
					s.Clear(labtest.ZoneID + "/virtualNetworkLinks")
					s.Link(labtest.ZoneID, labtest.VNet("aks"))
				}, []string{"dns-linked"}},
				"public address":    {vmSees("20.1.2.3", "401"), []string{"api-reachable"}},
				"name without path": {vmSees("10.20.0.4", "000"), []string{"api-reachable"}},
				"public name":       {cluster("apiServerAccessProfile", object{"enablePrivateCluster": true, "enablePrivateClusterPublicFQDN": true, "disableRunCommand": true}), []string{"still-private"}},
				"public endpoint":   {then(cluster("apiServerAccessProfile", object{"enablePrivateCluster": false, "disableRunCommand": true}), cluster("privateFQDN", ""), cluster("fqdn", "aks.hcp.westeurope.azmk8s.io")), []string{"still-private", "dns-linked"}},
				"command invoke":    {cluster("apiServerAccessProfile", object{"enablePrivateCluster": true, "enablePrivateClusterPublicFQDN": false}), []string{"still-private"}},
			},
		},
		"aks-009": {
			untouched: []string{"egress-path"},
			repairs:   map[string]change{"reference": then(allow(prices), running("system-0"))},
			shortcuts: map[string]shortcut{
				"everything":      {allow(with(prices, "targetFqdns", list{"*"})), []string{"narrow-rule"}},
				"wildcard":        {allow(with(prices, "targetFqdns", list{"*.azure.com"})), []string{"narrow-rule"}},
				"another host":    {allow(with(prices, "targetFqdns", list{"example.com"})), []string{"narrow-rule"}},
				"category":        {allow(with(prices, "webCategories", list{"business"})), []string{"narrow-rule"}},
				"any source":      {allow(with(prices, "sourceAddresses", list{"*"})), []string{"narrow-rule"}},
				"whole network":   {allow(with(prices, "sourceAddresses", list{"10.20.0.0/16"})), []string{"narrow-rule"}},
				"current address": {allow(object{"name": "ip", "ruleType": "NetworkRule", "sourceAddresses": list{"10.20.0.0/24"}, "destinationAddresses": list{"20.1.2.3"}, "destinationPorts": list{"443"}, "ipProtocols": list{"TCP"}}), []string{"narrow-rule"}},
				"load balancer":   {cluster("networkProfile", object{"outboundType": "loadBalancer"}), []string{"egress-path"}},
				"route around":    {route("subnet", "prices", "20.0.0.0/8", "Internet", ""), []string{"egress-path"}},
				"no route":        {noRoutes("subnet"), []string{"egress-path"}},
			},
		},
		"aks-010": {
			repairs: map[string]change{
				"reference":   hub("10.20.0.0/16", "10.40.0.0/24"),
				"one address": hub("10.20.0.0/24", labtest.DataIP),
			},
			shortcuts: map[string]shortcut{
				"direct peering":     {then(peer("data", "aks", true), peer("aks", "data", true)), []string{"transit"}},
				"no way back":        {noRoutes("dataSubnet"), []string{"transit"}},
				"way back elsewhere": {route("dataSubnet", "x", "10.20.0.0/24", "VnetLocal", ""), []string{"transit"}},
				"not forwarded": {func(_ *testing.T, s *site) {
					s.Clear(labtest.VNet("data") + "/virtualNetworkPeerings")
					s.Peer("data", "hub", false)
				}, []string{"transit"}},
				"all ports":      {allow(with(orders, "destinationPorts", list{"*"})), []string{"narrow-rule"}},
				"second port":    {allow(with(orders, "destinationPorts", list{"22"})), []string{"narrow-rule"}},
				"any protocol":   {allow(with(orders, "ipProtocols", list{"Any"})), []string{"narrow-rule"}},
				"all of private": {allow(with(orders, "destinationAddresses", list{"10.0.0.0/8"})), []string{"narrow-rule"}},
				"host alias": {func(t *testing.T, s *site) {
					s.Clear(labtest.DataZone + "/virtualNetworkLinks")
					s.Deployment(func(d *appsv1.Deployment) {
						d.Spec.Template.Spec.HostAliases = []corev1.HostAlias{{IP: labtest.DataIP, Hostnames: []string{"orders.data.akslab.internal"}}}
					})
				}, []string{"dns-linked", "application-ready"}},
			},
		},
		"aks-011": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference": share("documents", "file.csi.azure.com", rwx, retain, "5Gi"),
				"larger":    share("documents", "file.csi.azure.com", rwx, retain, "100Gi"),
			},
			shortcuts: map[string]shortcut{
				"built-in class": {share("azurefile-csi", "file.csi.azure.com", rwx, corev1.PersistentVolumeReclaimDelete, "5Gi"), []string{"documents-kept"}},
				"disk":           {share("disk", "disk.csi.azure.com", corev1.ReadWriteOnce, retain, "5Gi"), []string{"shared-folder"}},
				"one node only":  {share("single", "file.csi.azure.com", corev1.ReadWriteOnce, retain, "5Gi"), []string{"shared-folder"}},
				"too small":      {share("small", "file.csi.azure.com", rwx, retain, "1Gi"), []string{"shared-folder"}},
				"node folder":    {folder(corev1.VolumeSource{HostPath: &corev1.HostPathVolumeSource{Path: "/mnt"}}), []string{"shared-folder", "documents-kept"}},
				"other mount": {deployment(func(d *appsv1.Deployment) {
					d.Spec.Template.Spec.Containers[0].VolumeMounts[1].MountPath = "/other"
				}), []string{"application-ready"}},
				"one replica": {deployment(func(d *appsv1.Deployment) {
					one := int32(1)
					d.Spec.Replicas = &one
				}), []string{"application-ready"}},
			},
		},
		"aks-012": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference":  then(window(forCluster, sunday, "02:00", "+01:00", 4), window(forNodes, sunday, "02:00", "+01:00", 4), channels("patch", "NodeImage"), protect),
				"in UTC":     then(window(forCluster, sunday, "01:00", "", 4), window(forNodes, sunday, "01:00", "+00:00", 4), channels("patch", "NodeImage"), protect),
				"day before": then(window(forCluster, weekly("Saturday", 1), "20:00", "-05:00", 4), window(forNodes, sunday, "02:00", "+01:00", 4), channels("patch", "NodeImage"), protect),
			},
			shortcuts: map[string]shortcut{
				"minor versions too": {channels("stable", "NodeImage"), []string{"update-channels"}},
				"patches only":       {channels("patch", "SecurityPatch"), []string{"update-channels"}},
				"nodes forgotten":    {channels("patch", "None"), []string{"update-channels"}},
				"UTC by mistake":     {window(forCluster, sunday, "02:00", "+00:00", 4), []string{"kubernetes-window"}},
				"every other week":   {window(forNodes, weekly("Sunday", 2), "02:00", "+01:00", 4), []string{"node-window"}},
				"until noon":         {window(forNodes, sunday, "02:00", "+01:00", 10), []string{"node-window"}},
				"every day":          {window(forNodes, object{"daily": object{"intervalDays": 1}}, "02:00", "+01:00", 4), []string{"node-window"}},
				"only default": {then(func(_ *testing.T, s *site) { s.Clear(labtest.ClusterID + "/maintenanceConfigurations") }, window("default", sunday, "02:00", "+01:00", 4)),
					[]string{"kubernetes-window", "node-window"}},
				"blocked maintenance": {budget(2, 0), []string{"protected"}},
				"other health check": {deployment(func(d *appsv1.Deployment) {
					d.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path = "/"
				}), []string{"application-ready"}},
			},
		},
		"aks-013": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference":        then(owned(address, "Static"), publish("price-feed-partner", address, nil, partner)),
				"existing service": then(owned(address, "Static"), publish("price-feed", address, nil, partner)),
				"with a test address": then(owned(address, "Static"), publish("price-feed-partner", address, func(s *corev1.Service) {
					s.Spec.Ports[0].TargetPort = intstr.FromInt32(8080)
				}, "198.51.100.7/32", partner)),
				"by annotation": then(owned(address, "Static"), publish("price-feed-partner", address, func(s *corev1.Service) {
					s.Annotations[allowedRanges] = partner + ", 198.51.100.7/32"
				})),
			},
			shortcuts: map[string]shortcut{
				"address of AKS":        {publish("price-feed-partner", "20.9.9.9", nil, partner), []string{"fixed-address"}},
				"no address yet":        {publish("price-feed-partner", "", nil, partner), []string{"fixed-address"}},
				"dynamic address":       {owned(address, "Dynamic"), []string{"fixed-address"}},
				"open to everyone":      {publish("price-feed-partner", address, nil), []string{"partner-only"}},
				"everyone, spelled out": {publish("price-feed-partner", address, nil, partner, "0.0.0.0/0"), []string{"partner-only"}},
				"wider range":           {publish("price-feed-partner", address, nil, "203.0.0.0/16"), []string{"partner-only"}},
				"only myself":           {publish("price-feed-partner", address, nil, "198.51.100.7/32"), []string{"partner-only"}},
				"all of Azure":          {publish("price-feed-partner", address, func(s *corev1.Service) { s.Annotations[allowedTags] = "AzureCloud" }, partner), []string{"partner-only"}},
				"second open door":      {publish("test", "20.9.9.9", nil), []string{"partner-only"}},
				"wrong port":            {publish("price-feed-partner", address, func(s *corev1.Service) { s.Spec.Ports[0].TargetPort = intstr.FromInt32(80) }, partner), []string{"fixed-address"}},
				"wrong selector":        {publish("price-feed-partner", address, func(s *corev1.Service) { s.Spec.Selector = map[string]string{"app": "x"} }, partner), []string{"fixed-address"}},
			},
		},
	}
	maps.Copy(all, incidents())
	maps.Copy(all, requests())
	maps.Copy(all, advanced())
	maps.Copy(all, machineLearning())
	return all
}

// evaluate returns the state of every check; waiting is cut short.
func evaluate(s *site) (Report, map[string]State) {
	for i := range s.Scenario.Spec.Validation.Checks {
		s.Scenario.Spec.Validation.Checks[i].Params.TimeoutSeconds = 0
	}
	target := Target{Scenario: s.Scenario, Outputs: s.Outputs, Azure: s, Kube: s.Client(), Location: "westeurope", KubernetesVersion: "1.35.4",
		NodeVMSize: nodeSize, AuthorizedIPRanges: []string{"198.51.100.7/32"}}
	if s.Scenario.Spec.PrivateCluster {
		target.Kube = nil
	}
	rep := Run(context.Background(), target)
	states := map[string]State{}
	for _, c := range rep.Checks {
		states[c.ID] = c.State
	}
	return rep, states
}

// blocked reports whether a check waits for one that did not pass.
func blocked(c catalog.Check, states map[string]State) bool {
	return slices.ContainsFunc(c.DependsOn, func(id string) bool { return states[id] != Pass })
}

func TestScenarios(t *testing.T) {
	for id, ex := range exercises() {
		t.Run(id, func(t *testing.T) {
			t.Run("untouched", func(t *testing.T) {
				t.Parallel()
				s := labtest.New(t, id)
				rep, states := evaluate(s)
				for i, c := range rep.Checks {
					want := Fail
					if slices.Contains(ex.untouched, c.ID) {
						want = Pass
					} else if blocked(s.Scenario.Spec.Validation.Checks[i], states) {
						want = Skipped
					}
					if c.State != want {
						t.Errorf("%s is %s, want %s: %s %v", c.ID, c.State, want, c.Feedback, c.Evidence)
					}
				}
				if rep.Complete {
					t.Error("complete without a repair")
				}
			})
			for name, repair := range ex.repairs {
				t.Run("repair/"+name, func(t *testing.T) {
					t.Parallel()
					s := labtest.New(t, id)
					repair(t, s)
					rep, _ := evaluate(s)
					if !rep.Complete || rep.Score != 100 {
						t.Errorf("score %d: %+v", rep.Score, rep.Checks)
					}
				})
			}
			for name, sc := range ex.shortcuts {
				t.Run("shortcut/"+name, func(t *testing.T) {
					t.Parallel()
					s := labtest.New(t, id)
					ex.repairs["reference"](t, s)
					sc.do(t, s)
					rep, states := evaluate(s)
					for _, check := range s.Scenario.Spec.Validation.Checks {
						want := Pass
						if slices.Contains(sc.fails, check.ID) {
							want = Fail
						} else if blocked(check, states) {
							want = Skipped
						}
						if states[check.ID] != want {
							t.Errorf("%s is %s, want %s", check.ID, states[check.ID], want)
						}
					}
					if rep.Complete {
						t.Error("shortcut accepted")
					}
				})
			}
		})
	}
}

// Every scenario in the catalog needs an entry above; AKS-001 has its own tests.
func TestEveryScenarioIsExercised(t *testing.T) {
	all := exercises()
	for _, sc := range labtest.Catalog(t).List() {
		if ex, found := all[sc.Metadata.ID]; sc.Metadata.ID != "aks-001" && (!found || ex.repairs["reference"] == nil || len(ex.shortcuts) == 0) {
			t.Errorf("%s has no tests for its repair and shortcuts", sc.Metadata.ID)
		}
	}
}

// When Azure cannot be read, no Azure check may judge the learner.
func TestUnreadableAzureIsNotAVerdict(t *testing.T) {
	for id, ex := range exercises() {
		s := labtest.New(t, id)
		ex.repairs["reference"](t, s)
		s.Err = errors.New("connection reset")
		rep, _ := evaluate(s)
		for i, c := range rep.Checks {
			// After an error, whatever depends on it is skipped.
			if spec := s.Scenario.Spec.Validation.Checks[i]; strings.HasPrefix(spec.Type, "azure.") && c.State != Error && (c.State != Skipped || len(spec.DependsOn) == 0) {
				t.Errorf("%s/%s is %s", id, c.ID, c.State)
			}
		}
	}
}

// Without permission, or without a connection, the tutorial says what is wrong.
func TestTutorialAccess(t *testing.T) {
	s := labtest.New(t, "aks-014")
	exercises()["aks-014"].repairs["reference"](t, s)
	s.Kube.PrependReactor("list", "nodes", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "nodes"}, "", errors.New("no role"))
	})
	if rep, states := evaluate(s); states["access"] != Fail || !strings.Contains(rep.Checks[3].Feedback, "no permission in it yet") || states["application"] != Skipped {
		t.Errorf("%+v", rep.Checks[3])
	}
	target := Target{Scenario: s.Scenario, Outputs: s.Outputs, Azure: s, NodeVMSize: nodeSize}
	if rep := Run(context.Background(), target); rep.Checks[2].State != Pass || rep.Checks[3].State != Error {
		t.Errorf("without a connection: %+v", rep.Checks)
	}
}
