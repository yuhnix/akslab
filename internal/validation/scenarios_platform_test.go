package validation

import (
	"context"
	"slices"
	"testing"
	"time"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/yuhnix/akslab/internal/labtest"
)

// objects is the part of a typed client that the edits below use.
type objects[T any] interface {
	Get(ctx context.Context, name string, opts metav1.GetOptions) (T, error)
	Create(ctx context.Context, o T, opts metav1.CreateOptions) (T, error)
	Update(ctx context.Context, o T, opts metav1.UpdateOptions) (T, error)
	Delete(ctx context.Context, name string, opts metav1.DeleteOptions) error
}

func edited[T any](client func(*site) objects[T], name string, change func(T)) change {
	return func(t *testing.T, s *site) {
		o, err := client(s).Get(context.Background(), name, metav1.GetOptions{})
		ok(t, err)
		change(o)
		_, err = client(s).Update(context.Background(), o, metav1.UpdateOptions{})
		ok(t, err)
	}
}

func created[T any](client func(*site) objects[T], build func() T) change {
	return func(t *testing.T, s *site) {
		_, err := client(s).Create(context.Background(), build(), metav1.CreateOptions{})
		ok(t, err)
	}
}

func deleted[T any](client func(*site) objects[T], name string) change {
	return func(t *testing.T, s *site) {
		ok(t, client(s).Delete(context.Background(), name, metav1.DeleteOptions{}))
	}
}

func deployments(s *site) objects[*appsv1.Deployment] { return s.Kube.AppsV1().Deployments(ns) }
func services(s *site) objects[*corev1.Service]       { return s.Kube.CoreV1().Services(ns) }
func quotas(s *site) objects[*corev1.ResourceQuota]   { return s.Kube.CoreV1().ResourceQuotas(ns) }
func dnsMaps(s *site) objects[*corev1.ConfigMap]      { return s.Kube.CoreV1().ConfigMaps("kube-system") }
func bindings(s *site) objects[*rbacv1.RoleBinding]   { return s.Kube.RbacV1().RoleBindings(ns) }
func namespaces(s *site) objects[*corev1.Namespace]   { return s.Kube.CoreV1().Namespaces() }
func traineeQuotas(s *site) objects[*corev1.ResourceQuota] {
	return s.Kube.CoreV1().ResourceQuotas("trainees")
}
func traineeRanges(s *site) objects[*corev1.LimitRange] {
	return s.Kube.CoreV1().LimitRanges("trainees")
}
func claims(s *site) objects[*corev1.PersistentVolumeClaim] {
	return s.Kube.CoreV1().PersistentVolumeClaims(ns)
}
func policies(s *site) objects[*networkingv1.NetworkPolicy] {
	return s.Kube.NetworkingV1().NetworkPolicies(ns)
}
func scalers(s *site) objects[*autoscalingv2.HorizontalPodAutoscaler] {
	return s.Kube.AutoscalingV2().HorizontalPodAutoscalers(ns)
}
func budgets(s *site) objects[*policyv1.PodDisruptionBudget] {
	return s.Kube.PolicyV1().PodDisruptionBudgets(ns)
}
func hooks(s *site) objects[*admissionv1.ValidatingWebhookConfiguration] {
	return s.Kube.AdmissionregistrationV1().ValidatingWebhookConfigurations()
}
func cronJobs(s *site) objects[*batchv1.CronJob] { return s.Kube.BatchV1().CronJobs(ns) }
func jobs(s *site) objects[*batchv1.Job]         { return s.Kube.BatchV1().Jobs(ns) }

func app(edit func(*corev1.Container)) change {
	return deployment(func(d *appsv1.Deployment) { edit(&d.Spec.Template.Spec.Containers[0]) })
}

func resources(cpu, memory, limit string) change {
	return app(func(c *corev1.Container) {
		c.Resources = corev1.ResourceRequirements{Requests: corev1.ResourceList{}, Limits: corev1.ResourceList{}}
		if cpu != "" {
			c.Resources.Requests[corev1.ResourceCPU] = resource.MustParse(cpu)
		}
		if memory != "" {
			c.Resources.Requests[corev1.ResourceMemory] = resource.MustParse(memory)
		}
		if limit != "" {
			c.Resources.Limits[corev1.ResourceMemory] = resource.MustParse(limit)
		}
	})
}

func replicas(n int32) change {
	return deployment(func(d *appsv1.Deployment) { d.Spec.Replicas = &n })
}

func size(claim, capacity string) change {
	return edited(claims, claim, func(c *corev1.PersistentVolumeClaim) {
		c.Status.Capacity = corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(capacity)}
	})
}

// remade gives a claim the creation time of one that was made during the exercise.
func remade(claim string) change {
	return edited(claims, claim, func(c *corev1.PersistentVolumeClaim) {
		c.CreationTimestamp = metav1.NewTime(time.Time{}.Add(time.Hour))
	})
}

func named(name string) map[string]string {
	return map[string]string{"app.kubernetes.io/name": name}
}

// tillsRule replaces the ingress rules of the policy in AKS-019.
func tillsRule(rules ...networkingv1.NetworkPolicyIngressRule) change {
	return edited(policies, "allow-tills", func(p *networkingv1.NetworkPolicy) { p.Spec.Ingress = rules })
}

func rule(port intstr.IntOrString, from ...networkingv1.NetworkPolicyPeer) networkingv1.NetworkPolicyIngressRule {
	return networkingv1.NetworkPolicyIngressRule{From: from, Ports: []networkingv1.NetworkPolicyPort{{Port: &port}}}
}

func podsWith(labels map[string]string) networkingv1.NetworkPolicyPeer {
	return networkingv1.NetworkPolicyPeer{PodSelector: &metav1.LabelSelector{MatchLabels: labels}}
}

func subject(name string) change {
	return edited(bindings, "status-board", func(b *rbacv1.RoleBinding) { b.Subjects[0].Name = name })
}

// grants gives the status board a second role.
func grants(everywhere bool, resource string, verbs ...string) change {
	return func(t *testing.T, s *site) {
		ctx, opts := context.Background(), metav1.CreateOptions{}
		role := &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: "extra"}, Rules: []rbacv1.PolicyRule{{Resources: []string{resource}, Verbs: verbs}}}
		_, err := s.Kube.RbacV1().ClusterRoles().Create(ctx, role, opts)
		ok(t, err)
		ref := rbacv1.RoleRef{Kind: "ClusterRole", Name: "extra"}
		who := []rbacv1.Subject{{Kind: "ServiceAccount", Name: "status-board", Namespace: ns}}
		if everywhere {
			_, err = s.Kube.RbacV1().ClusterRoleBindings().Create(ctx, &rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "extra"}, RoleRef: ref, Subjects: who}, opts)
		} else {
			_, err = s.Kube.RbacV1().RoleBindings(ns).Create(ctx, &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "extra", Namespace: ns}, RoleRef: ref, Subjects: who}, opts)
		}
		ok(t, err)
	}
}

func liveness(edit func(*corev1.Probe)) change {
	return app(func(c *corev1.Container) { edit(c.LivenessProbe) })
}

func groupRules(rules ...object) change {
	return func(_ *testing.T, s *site) { s.Rules(rules...) }
}

func dnsData(edit func(map[string]string)) change {
	return edited(dnsMaps, "coredns-custom", func(c *corev1.ConfigMap) { edit(c.Data) })
}

func address(service, ip string) change {
	return func(_ *testing.T, s *site) { s.Address(service, ip) }
}

func networkRole(scope string) change {
	return func(_ *testing.T, s *site) {
		s.Grants = append(s.Grants, labtest.Role("Network Contributor", scope, "Microsoft.Network/*"))
	}
}

func incidents() map[string]exercise {
	const office = "/subnets/office"
	http := intstr.FromInt32(8080)
	tills := podsWith(named("tills"))
	allowed := func(source, port string) object {
		return labtest.SecurityRule("cluster-to-orders", 200, "Allow", "Tcp", source, port)
	}
	deny := labtest.SecurityRule("deny-other-traffic", 4000, "Deny", "*", "*", "*")
	policyFor := func(edit func(*networkingv1.NetworkPolicy)) change { return edited(policies, "default-deny", edit) }
	return map[string]exercise{
		"aks-015": {
			untouched: []string{"menu-unchanged"},
			repairs: map[string]change{"reference": then(
				edited(services, "menu", func(v *corev1.Service) { v.Spec.Selector = named("menu") }), running("system-0"))},
			shortcuts: map[string]shortcut{
				"published": {edited(services, "menu", func(v *corev1.Service) { v.Spec.Type = corev1.ServiceTypeLoadBalancer }), []string{"service-leads"}},
				"fixed address": {then(app(func(c *corev1.Container) { c.Env[0].Value = "http://10.244.0.7:8080/healthz" }),
					edited(services, "menu", func(v *corev1.Service) { v.Spec.Selector = named("menu-service") })), []string{"application-ready", "service-leads"}},
				"service deleted": {deleted(services, "menu"), []string{"service-leads"}},
				"other image": {edited(deployments, "menu", func(d *appsv1.Deployment) { d.Spec.Template.Spec.Containers[0].Image = "nginx" }),
					[]string{"menu-unchanged"}},
				"menu relabelled": {edited(deployments, "menu", func(d *appsv1.Deployment) { d.Spec.Template.Labels["app"] = "menu" }), []string{"menu-unchanged"}},
			},
		},
		"aks-016": {
			untouched: []string{"sensible-limit"},
			repairs:   map[string]change{"reference": then(resources("10m", "128Mi", "256Mi"), running("system-0"))},
			shortcuts: map[string]shortcut{
				"no limit":     {resources("10m", "128Mi", ""), []string{"sensible-limit"}},
				"huge limit":   {resources("10m", "128Mi", "8Gi"), []string{"sensible-limit"}},
				"less figures": {app(func(c *corev1.Container) { c.Args = []string{"true"} }), []string{"application-ready"}},
			},
		},
		"aks-017": {
			untouched: []string{"budget-unchanged"},
			repairs:   map[string]change{"reference": then(resources("200m", "96Mi", "256Mi"), running("system-0", "system-0", "system-0"))},
			shortcuts: map[string]shortcut{
				"larger budget": {edited(quotas, "team-budget", func(q *corev1.ResourceQuota) { q.Spec.Hard["requests.cpu"] = resource.MustParse("2") }), []string{"budget-unchanged"}},
				"no budget":     {deleted(quotas, "team-budget"), []string{"budget-unchanged"}},
				"two replicas":  {replicas(2), []string{"application-ready"}},
			},
		},
		"aks-018": {
			repairs: map[string]change{
				"reference": then(size("orders-data", "4Gi"), running("system-0")),
				"two GiB":   then(size("orders-data", "2Gi"), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"archive removed": {size("orders-data", "1Gi"), []string{"disk-kept"}},
				"claim replaced":  {remade("orders-data"), []string{"disk-kept"}},
				"emptyDir":        {folder(corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}), []string{"application-ready", "disk-kept"}},
				"other claim": {then(share("new", "disk.csi.azure.com", corev1.ReadWriteOnce, corev1.PersistentVolumeReclaimDelete, "4Gi")),
					[]string{"disk-kept"}},
			},
		},
		"aks-019": {
			untouched: []string{"default-deny"},
			repairs: map[string]change{
				"reference":   then(tillsRule(rule(http, tills)), running("system-0")),
				"named port":  then(tillsRule(rule(intstr.FromString("http"), tills)), running("system-0")),
				"second rule": then(tillsRule(rule(intstr.FromInt32(80), podsWith(map[string]string{"app": "tills"})), rule(http, tills)), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"every Pod here":     {tillsRule(rule(http, networkingv1.NetworkPolicyPeer{PodSelector: &metav1.LabelSelector{}})), []string{"only-the-tills"}},
				"everybody":          {tillsRule(rule(http)), []string{"only-the-tills"}},
				"every namespace":    {tillsRule(rule(http, tills, networkingv1.NetworkPolicyPeer{NamespaceSelector: &metav1.LabelSelector{}})), []string{"only-the-tills"}},
				"tills elsewhere":    {tillsRule(rule(http, networkingv1.NetworkPolicyPeer{NamespaceSelector: &metav1.LabelSelector{}, PodSelector: tills.PodSelector})), []string{"only-the-tills"}},
				"port of the name":   {tillsRule(rule(intstr.FromInt32(80), tills)), []string{"only-the-tills"}},
				"no default":         {deleted(policies, "default-deny"), []string{"default-deny"}},
				"default for others": {policyFor(func(p *networkingv1.NetworkPolicy) { p.Spec.PodSelector.MatchLabels = named("tills") }), []string{"default-deny"}},
				"open default":       {policyFor(func(p *networkingv1.NetworkPolicy) { p.Spec.Ingress = []networkingv1.NetworkPolicyIngressRule{{}} }), []string{"default-deny", "only-the-tills"}},
			},
		},
		"aks-020": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference": then(resources("100m", "96Mi", "256Mi"), scaling(true)),
				"busy now":  then(resources("100m", "96Mi", "256Mi"), scaling(true), replicas(4), running("system-0", "system-0", "system-0", "system-0")),
			},
			shortcuts: map[string]shortcut{
				"by hand":       {then(scaling(false), replicas(5), running(slices.Repeat([]string{"system-0"}, 5)...)), []string{"scales"}},
				"no autoscaler": {deleted(scalers, "tickets"), []string{"scales"}},
				"higher target": {scaler("tickets", func(h *autoscalingv2.HorizontalPodAutoscaler) {
					*h.Spec.Metrics[0].Resource.Target.AverageUtilization = 95
				}), []string{"scales"}},
				"smaller range": {scaler("tickets", func(h *autoscalingv2.HorizontalPodAutoscaler) { h.Spec.MaxReplicas = 3 }), []string{"scales"}},
				"memory instead": {scaler("tickets", func(h *autoscalingv2.HorizontalPodAutoscaler) {
					h.Spec.Metrics[0].Resource.Name = corev1.ResourceMemory
				}), []string{"scales"}},
			},
		},
		"aks-021": {
			repairs: map[string]change{"reference": then(subject("status-board"), running("system-0"))},
			shortcuts: map[string]shortcut{
				"whole cluster": {grants(true, "pods", "get", "list"), []string{"least-privilege"}},
				"edit":          {grants(false, "*", "*"), []string{"least-privilege"}},
				"view":          {grants(false, "configmaps", "get", "list"), []string{"least-privilege"}},
				"other account": {then(subject("default"), deployment(func(d *appsv1.Deployment) { d.Spec.Template.Spec.ServiceAccountName = "default" })), []string{"application-ready", "least-privilege"}},
			},
		},
		"aks-022": {
			untouched: []string{"still-guarded"},
			repairs: map[string]change{
				"reference": then(app(func(c *corev1.Container) { c.StartupProbe = c.LivenessProbe.DeepCopy() }), running("system-0")),
				"wait":      then(liveness(func(p *corev1.Probe) { p.InitialDelaySeconds = 90 }), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"no probe":    {app(func(c *corev1.Container) { c.LivenessProbe = nil }), []string{"still-guarded"}},
				"always fine": {liveness(func(p *corev1.Probe) { p.Exec.Command = []string{"true"} }), []string{"still-guarded"}},
				"very slow":   {liveness(func(p *corev1.Probe) { p.FailureThreshold = 20 }), []string{"still-guarded"}},
			},
		},
		"aks-023": {
			repairs: map[string]change{
				"reference": then(groupRules(allowed("10.20.0.0/24", "8080"), deny), running("system-0")),
				"new rule":  then(groupRules(labtest.SecurityRule("new", 210, "Allow", "Tcp", "10.20.0.0/24", "8080-8080"), deny), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"both ranges":    {groupRules(allowed("10.20.0.0/24", "8080"), allowed("10.20.100.0/24", "8080"), deny), []string{"narrow-rule"}},
				"whole network":  {groupRules(allowed("10.20.0.0/16", "8080"), deny), []string{"narrow-rule"}},
				"network tag":    {groupRules(allowed("VirtualNetwork", "8080"), deny), []string{"narrow-rule"}},
				"all ports":      {groupRules(allowed("10.20.0.0/24", "*"), deny), []string{"narrow-rule"}},
				"one node":       {groupRules(allowed("10.20.0.4", "8080"), deny), []string{"narrow-rule"}},
				"no denial":      {groupRules(allowed("10.20.0.0/24", "8080")), []string{"narrow-rule"}},
				"open to all":    {groupRules(allowed("*", "8080"), deny), []string{"narrow-rule"}},
				"denied earlier": {groupRules(allowed("10.20.0.0/24", "8080"), labtest.SecurityRule("first", 100, "Deny", "*", "*", "*")), []string{"narrow-rule"}},
				"no group": {func(_ *testing.T, s *site) {
					delete(s.Properties(s.Outputs.Resources["dataSubnet"].ResourceID), "networkSecurityGroup")
				}, []string{"narrow-rule"}},
			},
		},
		"aks-024": {
			untouched: []string{"other-team-kept", "dns-linked"},
			repairs: map[string]change{
				"reference": then(dnsData(func(d map[string]string) { delete(d, "data-team.server") }), running("system-0")),
				"to Azure": then(dnsData(func(d map[string]string) {
					d["data-team.server"] = "data.akslab.internal:53 { forward . 168.63.129.16 }"
				}), running("system-0")),
			},
			shortcuts: map[string]shortcut{
				"all settings removed": {deleted(dnsMaps, "coredns-custom"), []string{"other-team-kept"}},
				"other entry changed":  {dnsData(func(d map[string]string) { d["partner.server"] = "" }), []string{"other-team-kept"}},
				"host alias": {deployment(func(d *appsv1.Deployment) {
					d.Spec.Template.Spec.HostAliases = []corev1.HostAlias{{IP: "10.20.8.10", Hostnames: []string{"customers.data.akslab.internal"}}}
				}), []string{"application-ready"}},
				"no link": {func(_ *testing.T, s *site) { s.Clear(labtest.DataZone + "/virtualNetworkLinks") }, []string{"dns-linked"}},
			},
		},
		"aks-025": {
			repairs: map[string]change{"reference": then(deleted(hooks, "akslab-image-guard"), running("system-0", "system-0"))},
			shortcuts: map[string]shortcut{
				"registered again": {created(hooks, func() *admissionv1.ValidatingWebhookConfiguration {
					c := &admissionv1.ValidatingWebhookConfiguration{ObjectMeta: metav1.ObjectMeta{Name: "x"}}
					ignore := admissionv1.Ignore
					c.Webhooks = []admissionv1.ValidatingWebhook{{Name: "x", FailurePolicy: &ignore, ClientConfig: admissionv1.WebhookClientConfig{Service: &admissionv1.ServiceReference{Namespace: "image-guard", Name: "image-guard"}}}}
					return c
				}), []string{"no-dead-guards"}},
				"one replica": {replicas(1), []string{"application-ready"}},
			},
		},
		"aks-026": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference":     then(networkRole(labtest.VNet("aks")+office), address("intranet", "10.20.4.4")),
				"whole network": then(networkRole(labtest.VNet("aks")), address("intranet", "10.20.4.4")),
				"custom role": then(func(_ *testing.T, s *site) {
					s.Grants = append(s.Grants, labtest.Role("Office", labtest.VNet("aks")+office, "Microsoft.Network/virtualNetworks/subnets/read", "Microsoft.Network/virtualNetworks/subnets/join/action"))
				}, address("intranet", "10.20.4.4")),
			},
			shortcuts: map[string]shortcut{
				"group":        {networkRole(labtest.Group), []string{"network-access"}},
				"other subnet": {address("intranet", "10.20.0.9"), []string{"private-address"}},
				"public":       {address("intranet", "20.1.2.3"), []string{"private-address"}},
				"no address":   {edited(services, "intranet", func(v *corev1.Service) { v.Status = corev1.ServiceStatus{} }), []string{"private-address"}},
				"not published": {edited(services, "intranet", func(v *corev1.Service) { v.Spec.Type = corev1.ServiceTypeClusterIP }),
					[]string{"private-address"}},
				"wrong target": {edited(services, "intranet", func(v *corev1.Service) { v.Spec.Selector = named("x") }), []string{"private-address"}},
			},
		},
	}
}

func scaling(active bool) change {
	return func(_ *testing.T, s *site) { s.Scaling(active, "") }
}

func scaler(name string, edit func(*autoscalingv2.HorizontalPodAutoscaler)) change {
	return edited(scalers, name, edit)
}

func nightly(edit func(*batchv1.CronJobSpec)) change {
	return edited(cronJobs, "nightly-overview", func(j *batchv1.CronJob) { edit(&j.Spec) })
}

func trainees(edit func(corev1.ResourceList)) change {
	return edited(traineeQuotas, "trainees", func(q *corev1.ResourceQuota) { edit(q.Spec.Hard) })
}

func zones(names ...string) change {
	return func(_ *testing.T, s *site) {
		var nodes []string
		for i, z := range names {
			n := "zonal-" + string(rune('a'+i)) + z
			s.Node(n, "zonal", map[string]string{corev1.LabelTopologyZone: z})
			nodes = append(nodes, n)
		}
		s.Running(nodes...)
	}
}

func spread(when corev1.UnsatisfiableConstraintAction, key string) change {
	return deployment(func(d *appsv1.Deployment) {
		d.Spec.Template.Spec.TopologySpreadConstraints = []corev1.TopologySpreadConstraint{{MaxSkew: 1, TopologyKey: key, WhenUnsatisfiable: when, LabelSelector: &metav1.LabelSelector{MatchLabels: named("webshop")}}}
	})
}

// csiFolder puts a CSI volume behind the password folder of AKS-031.
func csiFolder(source corev1.VolumeSource) change {
	return deployment(func(d *appsv1.Deployment) {
		for i, v := range d.Spec.Template.Spec.Volumes {
			if v.Name == "secrets" {
				d.Spec.Template.Spec.Volumes[i].VolumeSource = source
			}
		}
	})
}

func requests() map[string]exercise {
	planned := func() *batchv1.CronJob {
		zone := "Europe/Amsterdam"
		return &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Name: "nightly-overview", Namespace: ns}, Spec: batchv1.CronJobSpec{Schedule: "0 2 * * *", TimeZone: &zone, ConcurrencyPolicy: batchv1.ForbidConcurrent}}
	}
	run := func(succeeded int32, command ...string) func() *batchv1.Job {
		return func() *batchv1.Job {
			j := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: ns, OwnerReferences: []metav1.OwnerReference{{Kind: "CronJob", Name: "nightly-overview"}}}}
			j.Spec.Template.Spec.Containers = []corev1.Container{{Command: command}}
			j.Status.Succeeded = succeeded
			return j
		}
	}
	good := run(1, "curl", "http://bookings/healthz")
	corner := func(level string) change {
		return created(namespaces, func() *corev1.Namespace {
			return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "trainees", Labels: map[string]string{"pod-security.kubernetes.io/enforce": level}}}
		})
	}
	both := corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("50m"), corev1.ResourceMemory: resource.MustParse("64Mi")}
	quota := func(cpu, memory corev1.ResourceName) change {
		return created(traineeQuotas, func() *corev1.ResourceQuota {
			return &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: "trainees", Namespace: "trainees"}, Spec: corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{
				cpu: resource.MustParse("1000m"), memory: resource.MustParse("2Gi"), corev1.ResourcePods: resource.MustParse("10")}}}
		})
	}
	defaults := created(traineeRanges, func() *corev1.LimitRange {
		return &corev1.LimitRange{ObjectMeta: metav1.ObjectMeta{Name: "defaults", Namespace: "trainees"}, Spec: corev1.LimitRangeSpec{Limits: []corev1.LimitRangeItem{{Type: corev1.LimitTypeContainer, Default: both, DefaultRequest: both}}}}
	})
	shop := func(edit func(*autoscalingv2.HorizontalPodAutoscalerSpec)) change {
		return scaler("webshop", func(h *autoscalingv2.HorizontalPodAutoscaler) { edit(&h.Spec) })
	}
	autoscale := created(scalers, func() *autoscalingv2.HorizontalPodAutoscaler {
		lowest, use, wait := int32(2), int32(60), int32(600)
		h := &autoscalingv2.HorizontalPodAutoscaler{ObjectMeta: metav1.ObjectMeta{Name: "webshop", Namespace: ns}}
		h.Spec = autoscalingv2.HorizontalPodAutoscalerSpec{MinReplicas: &lowest, MaxReplicas: 6, ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: "webshop"},
			Metrics:  []autoscalingv2.MetricSpec{{Type: autoscalingv2.ResourceMetricSourceType, Resource: &autoscalingv2.ResourceMetricSource{Name: corev1.ResourceCPU, Target: autoscalingv2.MetricTarget{Type: autoscalingv2.UtilizationMetricType, AverageUtilization: &use}}}},
			Behavior: &autoscalingv2.HorizontalPodAutoscalerBehavior{ScaleDown: &autoscalingv2.HPAScalingRules{StabilizationWindowSeconds: &wait}}}
		return h
	})
	copyClaim := func(source *corev1.TypedLocalObjectReference, volume string) change {
		return func(t *testing.T, s *site) {
			_ = claims(s).Delete(context.Background(), "catalog-test-data", metav1.DeleteOptions{})
			created(claims, func() *corev1.PersistentVolumeClaim {
				return &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "catalog-test-data", Namespace: ns}, Spec: corev1.PersistentVolumeClaimSpec{DataSource: source}}
			})(t, s)
			s.Bound("catalog-test-data", volume, "4Gi")
		}
	}
	copied := func(t *testing.T, s *site) {
		d, err := deployments(s).Get(context.Background(), "catalog", metav1.GetOptions{})
		ok(t, err)
		d = d.DeepCopy()
		d.Name, d.ResourceVersion = "catalog-test", ""
		for i, v := range d.Spec.Template.Spec.Volumes {
			if v.PersistentVolumeClaim != nil {
				d.Spec.Template.Spec.Volumes[i].PersistentVolumeClaim = &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "catalog-test-data"}
			}
		}
		_, err = deployments(s).Create(context.Background(), d, metav1.CreateOptions{})
		ok(t, err)
	}
	snapshot := &corev1.TypedLocalObjectReference{Kind: "VolumeSnapshot", Name: "catalog-data"}
	kept := func(_ *testing.T, s *site) {
		s.Append(labtest.Snapshots, "snapshot-1", object{"provisioningState": "Succeeded"})
	}
	vaultFolder := func(edit func(*corev1.CSIVolumeSource)) change {
		c := &corev1.CSIVolumeSource{Driver: "secrets-store.csi.k8s.io", VolumeAttributes: map[string]string{"secretProviderClass": "webshop"}}
		if edit != nil {
			edit(c)
		}
		return csiFolder(corev1.VolumeSource{CSI: c})
	}
	protected := func(desired, allowed int32) change {
		return func(t *testing.T, s *site) {
			_ = budgets(s).Delete(context.Background(), "webshop", metav1.DeleteOptions{})
			created(budgets, func() *policyv1.PodDisruptionBudget {
				return &policyv1.PodDisruptionBudget{ObjectMeta: metav1.ObjectMeta{Name: "webshop", Namespace: ns}, Spec: policyv1.PodDisruptionBudgetSpec{Selector: &metav1.LabelSelector{MatchLabels: named("webshop")}}}
			})(t, s)
			s.Budget(desired, allowed)
		}
	}
	const hard, wish = corev1.DoNotSchedule, corev1.ScheduleAnyway
	return map[string]exercise{
		"aks-027": {
			untouched: []string{"application-ready"},
			repairs:   map[string]change{"reference": then(created(cronJobs, planned), created(jobs, good))},
			shortcuts: map[string]shortcut{
				"UTC":           {nightly(func(j *batchv1.CronJobSpec) { j.TimeZone = nil }), []string{"planned"}},
				"other hour":    {nightly(func(j *batchv1.CronJobSpec) { j.Schedule = "0 1 * * *" }), []string{"planned"}},
				"every minute":  {nightly(func(j *batchv1.CronJobSpec) { j.Schedule = "* 2 * * *" }), []string{"planned"}},
				"overlap":       {nightly(func(j *batchv1.CronJobSpec) { j.ConcurrencyPolicy = batchv1.AllowConcurrent }), []string{"planned"}},
				"suspended":     {nightly(func(j *batchv1.CronJobSpec) { on := true; j.Suspend = &on }), []string{"planned"}},
				"never tried":   {deleted(jobs, "test"), []string{"has-run"}},
				"failed":        {then(deleted(jobs, "test"), created(jobs, run(0, "curl", "http://bookings/healthz"))), []string{"has-run"}},
				"does nothing":  {then(deleted(jobs, "test"), created(jobs, run(1, "true"))), []string{"has-run"}},
				"site is down":  {func(_ *testing.T, s *site) { s.Stuck("Unhealthy", "x") }, []string{"application-ready"}},
				"only the job":  {deleted(cronJobs, "nightly-overview"), []string{"planned"}},
				"separate work": {edited(jobs, "test", func(j *batchv1.Job) { j.OwnerReferences = nil }), []string{"has-run"}},
			},
		},
		"aks-028": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference":   then(corner("restricted"), quota(corev1.ResourceRequestsCPU, corev1.ResourceRequestsMemory), defaults),
				"short names": then(corner("restricted"), quota(corev1.ResourceCPU, corev1.ResourceMemory), defaults),
			},
			shortcuts: map[string]shortcut{
				"more CPU":     {trainees(func(l corev1.ResourceList) { l[corev1.ResourceRequestsCPU] = resource.MustParse("4") }), []string{"limited"}},
				"no Pod limit": {trainees(func(l corev1.ResourceList) { delete(l, corev1.ResourcePods) }), []string{"limited"}},
				"no quota":     {deleted(traineeQuotas, "trainees"), []string{"limited"}},
				"no defaults":  {deleted(traineeRanges, "defaults"), []string{"defaults"}},
				"only memory": {edited(traineeRanges, "defaults", func(r *corev1.LimitRange) {
					r.Spec.Limits[0].Default = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("64Mi")}
				}), []string{"defaults"}},
				"per Pod":  {edited(traineeRanges, "defaults", func(r *corev1.LimitRange) { r.Spec.Limits[0].Type = corev1.LimitTypePod }), []string{"defaults"}},
				"baseline": {edited(namespaces, "trainees", func(n *corev1.Namespace) { n.Labels["pod-security.kubernetes.io/enforce"] = "baseline" }), []string{"safe"}},
				"only a notice": {edited(namespaces, "trainees", func(n *corev1.Namespace) {
					n.Labels = map[string]string{"pod-security.kubernetes.io/warn": "restricted"}
				}), []string{"safe"}},
			},
		},
		"aks-029": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference": then(autoscale, scaling(true)),
				"longer wait": then(autoscale, scaling(true), shop(func(h *autoscalingv2.HorizontalPodAutoscalerSpec) {
					*h.Behavior.ScaleDown.StabilizationWindowSeconds = 900
				})),
				"already bigger": then(autoscale, scaling(true), replicas(3), running("system-0", "system-0", "system-0")),
			},
			shortcuts: map[string]shortcut{
				"default pause": {shop(func(h *autoscalingv2.HorizontalPodAutoscalerSpec) { h.Behavior = nil }), []string{"scales"}},
				"short pause": {shop(func(h *autoscalingv2.HorizontalPodAutoscalerSpec) {
					*h.Behavior.ScaleDown.StabilizationWindowSeconds = 60
				}), []string{"scales"}},
				"too expensive": {shop(func(h *autoscalingv2.HorizontalPodAutoscalerSpec) { h.MaxReplicas = 20 }), []string{"scales"}},
				"down to one":   {shop(func(h *autoscalingv2.HorizontalPodAutoscalerSpec) { h.MinReplicas = nil }), []string{"scales"}},
				"not measuring": {scaling(false), []string{"scales"}},
				"two of them": {created(scalers, func() *autoscalingv2.HorizontalPodAutoscaler {
					h := &autoscalingv2.HorizontalPodAutoscaler{ObjectMeta: metav1.ObjectMeta{Name: "second", Namespace: ns}}
					h.Spec.ScaleTargetRef = autoscalingv2.CrossVersionObjectReference{Kind: "Deployment", Name: "webshop"}
					return h
				}), []string{"scales"}},
			},
		},
		"aks-030": {
			untouched: []string{"original-kept", "application-ready"},
			repairs:   map[string]change{"reference": then(kept, copyClaim(snapshot, "pv-copy"), copied, copyReady(1))},
			shortcuts: map[string]shortcut{
				"empty disk":         {copyClaim(nil, "pv-empty"), []string{"copy"}},
				"clone":              {copyClaim(&corev1.TypedLocalObjectReference{Kind: "PersistentVolumeClaim", Name: "catalog-data"}, "pv-clone"), []string{"copy"}},
				"snapshot gone":      {func(_ *testing.T, s *site) { s.Clear(labtest.Snapshots) }, []string{"snapshot"}},
				"copy not ready":     {copyReady(0), []string{"copy"}},
				"no copy":            {deleted(deployments, "catalog-test"), []string{"copy"}},
				"original replaced":  {remade("catalog-data"), []string{"original-kept"}},
				"catalog switched":   {folder(corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "catalog-test-data"}}), []string{"original-kept", "copy"}},
				"catalog turned off": {replicas(0), []string{"application-ready"}},
			},
		},
		"aks-031": {
			untouched: []string{"no-stored-secrets", "application-ready"},
			repairs:   map[string]change{"reference": then(federate(ns, "webshop"), grant("Key Vault Secrets User", labtest.VaultID, readSecret), vaultFolder(nil))},
			shortcuts: map[string]shortcut{
				"still empty":       {csiFolder(corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}), []string{"from-the-vault"}},
				"Kubernetes Secret": {then(storedSecret, csiFolder(corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "db"}})), []string{"from-the-vault", "no-stored-secrets"}},
				"stored password":   {vaultFolder(func(c *corev1.CSIVolumeSource) { c.NodePublishSecretRef = &corev1.LocalObjectReference{Name: "x"} }), []string{"from-the-vault"}},
				"other driver":      {vaultFolder(func(c *corev1.CSIVolumeSource) { c.Driver = "file.csi.azure.com" }), []string{"from-the-vault"}},
				"everybody trusted": {federate("default", "default"), []string{"federation"}},
				"administrator":     {grant("Key Vault Administrator", labtest.VaultID, "Microsoft.KeyVault/vaults/*"), []string{"vault-access"}},
				"in the settings": {app(func(c *corev1.Container) { c.Env = append(c.Env, corev1.EnvVar{Name: "PASSWORD", Value: "x"}) }),
					[]string{"application-ready"}},
			},
		},
		"aks-032": {
			untouched: []string{"application-ready"},
			repairs: map[string]change{
				"reference": then(zones("westeurope-1", "westeurope-2"), spread(hard, corev1.LabelTopologyZone), protected(1, 1)),
				"anti-affinity": then(zones("westeurope-1", "westeurope-3"), protected(1, 1), deployment(func(d *appsv1.Deployment) {
					d.Spec.Template.Spec.Affinity = &corev1.Affinity{PodAntiAffinity: &corev1.PodAntiAffinity{RequiredDuringSchedulingIgnoredDuringExecution: []corev1.PodAffinityTerm{
						{TopologyKey: corev1.LabelTopologyZone, LabelSelector: &metav1.LabelSelector{MatchLabels: named("webshop")}}}}}
				})),
			},
			shortcuts: map[string]shortcut{
				"only a wish":       {spread(wish, corev1.LabelTopologyZone), []string{"in-two-zones"}},
				"per machine":       {spread(hard, corev1.LabelHostname), []string{"in-two-zones"}},
				"by chance":         {deployment(func(d *appsv1.Deployment) { d.Spec.Template.Spec.TopologySpreadConstraints = nil }), []string{"in-two-zones"}},
				"one zone":          {running("zonal-awesteurope-1", "zonal-awesteurope-1"), []string{"in-two-zones"}},
				"node without zone": {then(zones("0"), running("zonal-awesteurope-1", "zonal-a0")), []string{"in-two-zones"}},
				"no budget":         {deleted(budgets, "webshop"), []string{"protected"}},
				"blocked budget":    {protected(2, 0), []string{"protected"}},
			},
		},
	}
}

func copyReady(n int32) change {
	return edited(deployments, "catalog-test", func(d *appsv1.Deployment) { d.Status.ReadyReplicas = n })
}
