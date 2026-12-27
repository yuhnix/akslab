package validation

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/kubernetes"
	"github.com/yuhnix/akslab/internal/manifest"
	"github.com/yuhnix/akslab/internal/safety"
)

// workload returns the application's Deployment as it is now.
func (t Target) workload(ctx context.Context) (*appsv1.Deployment, error) {
	w := t.Scenario.Spec.Workload
	return t.Kube.AppsV1().Deployments(w.Namespace).Get(ctx, w.Deployment, metav1.GetOptions{})
}

// until repeats one look until it passes or the time is up; what the learner just
// changed may still be taking effect.
func until(ctx context.Context, p catalog.Params, look func() (verdict, error)) (verdict, error) {
	deadline := time.Now().Add(p.Timeout())
	for {
		v, err := look()
		if err != nil || v.state == Pass || !time.Now().Before(deadline) {
			return v, err
		}
		select {
		case <-ctx.Done():
			return verdict{}, ctx.Err()
		case <-time.After(kubernetes.PollInterval):
		}
	}
}

// unchanged passes while an object that is not part of the problem is as shipped.
func unchanged(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	raw, err := manifest.All(t.Scenario, t.Outputs, t.Location)
	if err != nil {
		return verdict{}, err
	}
	ns, what := t.Scenario.Spec.Workload.Namespace, p.Kind+" "+p.Name
	same := false
	switch p.Kind {
	case "Deployment":
		want, werr := kubernetes.Original(raw, ns, p.Name)
		if werr != nil {
			return verdict{}, werr
		}
		var got *appsv1.Deployment
		if got, err = t.Kube.AppsV1().Deployments(ns).Get(ctx, p.Name, metav1.GetOptions{}); err == nil {
			same = len(kubernetes.WorkloadChanges(want, got, "")) == 0 && equality.Semantic.DeepEqual(want.Spec.Template.Labels, got.Spec.Template.Labels)
		}
	case "ResourceQuota":
		want, werr := kubernetes.Shipped[*corev1.ResourceQuota](raw, ns, p.Name)
		if werr != nil {
			return verdict{}, werr
		}
		var got *corev1.ResourceQuota
		if got, err = t.Kube.CoreV1().ResourceQuotas(ns).Get(ctx, p.Name, metav1.GetOptions{}); err == nil {
			same = equality.Semantic.DeepEqual(want.Spec, got.Spec)
		}
	case "NetworkPolicy":
		want, werr := kubernetes.Shipped[*networkingv1.NetworkPolicy](raw, ns, p.Name)
		if werr != nil {
			return verdict{}, werr
		}
		var got *networkingv1.NetworkPolicy
		if got, err = t.Kube.NetworkingV1().NetworkPolicies(ns).Get(ctx, p.Name, metav1.GetOptions{}); err == nil {
			same = equality.Semantic.DeepEqual(want.Spec, got.Spec)
		}
	case "ConfigMap":
		want, werr := kubernetes.Shipped[*corev1.ConfigMap](raw, ns, p.Name)
		if werr != nil {
			return verdict{}, werr
		}
		var got *corev1.ConfigMap
		if got, err = t.Kube.CoreV1().ConfigMaps(ns).Get(ctx, p.Name, metav1.GetOptions{}); err == nil {
			same = maps.Equal(want.Data, got.Data) && len(got.BinaryData) == 0
		}
	case "DNSEntry":
		want, werr := kubernetes.ShippedDNSEntry(raw, ns, p.Name)
		if werr != nil {
			return verdict{}, werr
		}
		var got map[string]string
		if got, err = kubernetes.DNSSettings(ctx, t.Kube); err == nil {
			same = strings.TrimSpace(got[p.Name]) == strings.TrimSpace(want)
		}
	default:
		return verdict{}, fmt.Errorf("cannot compare kind %q", p.Kind)
	}
	switch {
	case apierrors.IsNotFound(err):
		return fail("Something that had to stay was removed.", what)
	case err != nil:
		return verdict{}, err
	case !same:
		return fail("Something that had to stay as it was has changed.", what)
	}
	return pass("What had to stay is unchanged.", what)
}

// serviceReaches passes when a name inside the cluster leads to a running backend.
func serviceReaches(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	s, err := t.Kube.CoreV1().Services(ns).Get(ctx, p.Service, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fail("The service no longer exists.", "service "+p.Service)
	}
	if err != nil {
		return verdict{}, err
	}
	if s.Spec.Type != corev1.ServiceTypeClusterIP {
		return fail("The service was made reachable from outside the cluster, which nobody asked for.", "type "+string(s.Spec.Type))
	}
	ok, err := kubernetes.ServiceReaches(ctx, t.Kube, s, p.Deployment, int32(p.Port)) //nolint:gosec // at most 65535, by schema
	if err != nil {
		return verdict{}, err
	}
	if !ok {
		return fail("The service does not lead to the running Pods it is meant for.", "service "+p.Service, "selector "+labels.Set(s.Spec.Selector).String())
	}
	return pass("The service leads to the running Pods.", "service "+p.Service)
}

// memoryLimit passes while the application still has a sensible limit.
func memoryLimit(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	d, err := t.workload(ctx)
	if err != nil {
		return verdict{}, err
	}
	var evidence []string
	for _, c := range d.Spec.Template.Spec.Containers {
		limit, ok := c.Resources.Limits[corev1.ResourceMemory]
		if !ok {
			return fail("The application no longer has a memory limit, so it can take the memory of its neighbours.", "container "+c.Name)
		}
		evidence = append(evidence, "container "+c.Name+": "+limit.String())
		if limit.Value() > int64(p.MaxMiB)<<20 {
			return fail("The memory limit is far more than the application needs.", evidence...)
		}
	}
	return pass("The application still has a sensible memory limit.", evidence...)
}

// volumeKept passes when the application still uses the disk it started with, and it
// is large enough. A claim of the same name that was made later is another disk.
func volumeKept(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	raw, err := manifest.All(t.Scenario, t.Outputs, t.Location)
	if err != nil {
		return verdict{}, err
	}
	w := t.Scenario.Spec.Workload
	original, err := kubernetes.Original(raw, w.Namespace, w.Deployment)
	if err != nil {
		return verdict{}, err
	}
	ns, err := t.Kube.CoreV1().Namespaces().Get(ctx, w.Namespace, metav1.GetOptions{})
	if err != nil {
		return verdict{}, err
	}
	all, bad, err := t.volumes(ctx)
	if err != nil || bad != nil {
		return orZero(bad), err
	}
	names := map[string]string{}
	for _, v := range original.Spec.Template.Spec.Volumes {
		if v.PersistentVolumeClaim != nil {
			names[v.Name] = v.PersistentVolumeClaim.ClaimName
		}
	}
	var evidence []string
	for _, v := range all {
		c := v.Claim
		if c.Name != names[v.Name] || c.CreationTimestamp.Sub(ns.CreationTimestamp.Time) > 5*time.Minute {
			return fail("The application no longer uses the disk with its original data.", "claim "+c.Name)
		}
		if c.Status.Phase != corev1.ClaimBound || v.Volume == nil {
			return fail("The storage claim is not bound to a volume.", "claim "+c.Name)
		}
		size := c.Status.Capacity[corev1.ResourceStorage]
		evidence = append(evidence, "claim "+c.Name+" has "+size.String())
		if size.Value() < int64(p.MinGiB)<<30 {
			return fail("The disk is smaller than asked for. After a change it takes a minute before the new size is visible.", evidence...)
		}
	}
	return pass("The application still has its original disk, and it is large enough.", evidence...)
}

// networkPolicy passes when only the application can reach a backend.
func networkPolicy(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	list, err := t.Kube.NetworkingV1().NetworkPolicies(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	backend, err := t.Kube.AppsV1().Deployments(ns).Get(ctx, p.Deployment, metav1.GetOptions{})
	if err != nil {
		return verdict{}, err
	}
	var own map[string]string
	if k, v, ok := strings.Cut(p.Label, "="); ok { // the callers, when that is not the workload
		own = map[string]string{k: v}
	} else if app, err := t.workload(ctx); err == nil {
		own = app.Spec.Template.Labels
	} else {
		return verdict{}, err
	}
	port := int32(p.Port) //nolint:gosec // at most 65535, by schema
	for _, c := range []struct {
		from     kubernetes.Origin
		want     bool
		feedback string
	}{
		{kubernetes.Origin{SameNamespace: true, Labels: own}, true, "The network policies do not let the application through."},
		{kubernetes.Origin{SameNamespace: true, Labels: stranger}, false, "Other applications in the namespace can reach the backend as well."},
		{kubernetes.Origin{Labels: stranger}, false, "Applications in other namespaces can reach the backend as well."},
		{kubernetes.Origin{Labels: own}, false, "Pods in other namespaces can reach the backend as well."},
	} {
		if kubernetes.Admits(list.Items, backend, c.from, port) != c.want {
			return fail(c.feedback, fmt.Sprintf("%s, port %d, %d policies", p.Deployment, port, len(list.Items)))
		}
	}
	return pass("Only the application can reach the backend.")
}

// autoscaler passes when the application scales as agreed and the autoscaler works.
func autoscaler(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	return until(ctx, p, func() (verdict, error) {
		all, err := kubernetes.Autoscalers(ctx, t.Kube, w.Namespace, w.Deployment)
		if err != nil {
			return verdict{}, err
		}
		if len(all) != 1 {
			return fail("The application needs exactly one autoscaler.", fmt.Sprintf("%d found", len(all)))
		}
		h := all[0]
		lowest, target := int32(1), int32(0)
		if h.Spec.MinReplicas != nil {
			lowest = *h.Spec.MinReplicas
		}
		for _, m := range h.Spec.Metrics {
			if m.Resource != nil && m.Resource.Name == corev1.ResourceCPU && m.Resource.Target.AverageUtilization != nil {
				target = *m.Resource.Target.AverageUtilization
			}
		}
		evidence := []string{fmt.Sprintf("%s: %d to %d replicas at %d%% CPU", h.Name, lowest, h.Spec.MaxReplicas, target)}
		if lowest != p.MinReplicas || h.Spec.MaxReplicas != p.MaxReplicas || target != p.Percent {
			return fail("The autoscaler does not have the agreed limits.", evidence...)
		}
		if p.Seconds > 0 {
			wait := int32(300) // the Kubernetes default
			if b := h.Spec.Behavior; b != nil && b.ScaleDown != nil && b.ScaleDown.StabilizationWindowSeconds != nil {
				wait = *b.ScaleDown.StabilizationWindowSeconds
			}
			if wait < p.Seconds {
				return fail("The autoscaler removes replicas sooner than agreed.", append(evidence, fmt.Sprintf("waits %d seconds", wait))...)
			}
		}
		if ok, why := kubernetes.ScalingActive(h); !ok {
			return fail("The autoscaler cannot do its work. New replicas need a few minutes before they are measured.", append(evidence, why)...)
		}
		return pass("The application scales as agreed.", evidence...)
	})
}

// permissions passes when the application may do what it needs in the Kubernetes API
// and nothing more.
func permissions(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	for want, requests := range map[bool][]string{true: p.Allowed, false: p.Denied} {
		for _, r := range requests {
			f := strings.Fields(r)
			in := w.Namespace
			if len(f) == 3 {
				in = "" // everywhere
			}
			ok, err := kubernetes.May(ctx, t.Kube, w.Namespace, w.ServiceAccount, f[0], f[1], in)
			if err != nil {
				return verdict{}, err
			}
			if ok && !want {
				return fail("The application may do more than it needs.", "allowed: "+r)
			}
			if !ok && want {
				return fail("The application may not do what it needs.", "denied: "+r)
			}
		}
	}
	return pass("The application may do what it needs and nothing more.", p.Allowed...)
}

// livenessProbe passes while a hanging application is still noticed in time.
func livenessProbe(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	raw, err := manifest.All(t.Scenario, t.Outputs, t.Location)
	if err != nil {
		return verdict{}, err
	}
	w := t.Scenario.Spec.Workload
	original, err := kubernetes.Original(raw, w.Namespace, w.Deployment)
	if err != nil {
		return verdict{}, err
	}
	current, err := t.workload(ctx)
	if err != nil {
		return verdict{}, err
	}
	want := original.Spec.Template.Spec.Containers[0].LivenessProbe
	var got *corev1.Probe
	if c := current.Spec.Template.Spec.Containers; len(c) > 0 {
		got = c[0].LivenessProbe
	}
	if got == nil || !equality.Semantic.DeepEqual(got.ProbeHandler, want.ProbeHandler) {
		return fail("The liveness probe was removed or tests something else, so a hanging application is no longer noticed.")
	}
	period, failures := got.PeriodSeconds, got.FailureThreshold
	if period == 0 {
		period = 10
	}
	if failures == 0 {
		failures = 3
	}
	evidence := fmt.Sprintf("restart after %d seconds without a sign of life", period*failures)
	if period*failures > p.Seconds {
		return fail("It takes too long before a hanging application is restarted.", evidence)
	}
	return pass("A hanging application is still noticed in time.", evidence)
}

// securityRules passes when the cluster can reach a service on a VM through the
// network security group, and others cannot.
func securityRules(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	group, err := t.Outputs.Resource(p.SecurityGroup)
	if err != nil {
		return verdict{}, err
	}
	subnet, err := t.Outputs.Resource(p.Subnet)
	if err != nil {
		return verdict{}, err
	}
	vm, err := t.Outputs.Resource(p.VM)
	if err != nil {
		return verdict{}, err
	}
	to, err := netip.ParseAddr(vm.PrivateIP)
	if err != nil {
		return verdict{}, err
	}
	old, err := netip.ParsePrefix(p.CIDR)
	if err != nil {
		return verdict{}, err
	}
	_, nodes, err := t.clusterSubnet(ctx)
	if err != nil {
		return verdict{}, err
	}
	s, err := azure.GetSubnet(ctx, t.Azure, subnet.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	rules, err := azure.SecurityRules(ctx, t.Azure, group.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	if g := s.Properties.SecurityGroup; g == nil || !strings.EqualFold(g.ID, group.ResourceID) {
		return fail("The network security group no longer protects the data subnet.", "subnet "+subnet.Name)
	}
	first, last := nodes.Addr().Next(), lastAddress(nodes)
	for _, c := range []struct {
		from     netip.Addr
		port     int
		want     bool
		feedback string
	}{
		{first, p.Port, true, "The rules do not let the cluster through."},
		{last, p.Port, true, "The rules let only a part of the cluster's nodes through."},
		{first, 22, false, "The cluster can reach other ports as well."},
		{first, p.Port + 1, false, "The cluster can reach other ports as well."},
		{old.Addr().Next(), p.Port, false, "The old range still has access, and another department uses it now."},
		{last.Next().Next(), p.Port, false, "Other parts of the network have access as well."},
		{netip.MustParseAddr("203.0.113.7"), p.Port, false, "The internet has access as well."},
	} {
		if ok, rule := azure.Admits(rules, c.from, to, c.port); ok != c.want {
			return fail(c.feedback, fmt.Sprintf("%s to port %d is decided by %s", c.from, c.port, rule))
		}
	}
	return pass("Only the cluster can reach the service on the VM.", "from "+nodes.String()+fmt.Sprintf(" to port %d", p.Port))
}

// lastAddress returns the highest address of an IPv4 range that a machine can have.
func lastAddress(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	n := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	n += 1<<(32-p.Bits()) - 2
	return netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}) //nolint:gosec // the four bytes of an address
}

// webhooks passes when nothing that is gone still judges new Pods.
func webhooks(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	dead, err := kubernetes.DeadWebhooks(ctx, t.Kube, t.Scenario.Spec.Workload.Namespace)
	if err != nil {
		return verdict{}, err
	}
	if len(dead) > 0 {
		return fail("Kubernetes still asks a service that does not exist about new Pods.", dead...)
	}
	return pass("Every webhook that judges new Pods can answer.")
}

// internalAddress passes when the application has a private address in the agreed
// subnet.
func internalAddress(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	res, err := t.Outputs.Resource(p.Subnet)
	if err != nil {
		return verdict{}, err
	}
	subnet, err := azure.GetSubnet(ctx, t.Azure, res.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	prefix, err := netip.ParsePrefix(subnet.Prefix())
	if err != nil {
		return verdict{}, err
	}
	w := t.Scenario.Spec.Workload
	return until(ctx, p, func() (verdict, error) {
		s, err := t.Kube.CoreV1().Services(w.Namespace).Get(ctx, p.Service, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return fail("The service no longer exists.", "service "+p.Service)
		}
		if err != nil {
			return verdict{}, err
		}
		if s.Spec.Type != corev1.ServiceTypeLoadBalancer {
			return fail("The service no longer asks for a load balancer.", "type "+string(s.Spec.Type))
		}
		if len(s.Status.LoadBalancer.Ingress) == 0 {
			return fail("The service has no address yet. After a change of permissions Azure can need several minutes.", "service "+p.Service)
		}
		for _, in := range s.Status.LoadBalancer.Ingress {
			if a, err := netip.ParseAddr(in.IP); err != nil || !prefix.Contains(a) {
				return fail("The service has an address, but not in the agreed subnet.", in.IP+" is outside "+prefix.String())
			}
		}
		ok, err := kubernetes.ServiceReaches(ctx, t.Kube, s, w.Deployment, int32(p.Port)) //nolint:gosec // at most 65535, by schema
		if err != nil {
			return verdict{}, err
		}
		if !ok {
			return fail("The service does not lead to the application.", "service "+p.Service)
		}
		return pass("The application has a private address in the agreed subnet.", s.Status.LoadBalancer.Ingress[0].IP)
	})
}

// cronJob passes when the requested job is planned as agreed.
func cronJob(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	j, err := t.Kube.BatchV1().CronJobs(t.Scenario.Spec.Workload.Namespace).Get(ctx, p.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fail("The job does not exist yet.", "expected CronJob "+p.Name)
	}
	if err != nil {
		return verdict{}, err
	}
	zone := "none"
	if j.Spec.TimeZone != nil {
		zone = *j.Spec.TimeZone
	}
	evidence := []string{"schedule " + j.Spec.Schedule, "time zone " + zone, "overlap " + string(j.Spec.ConcurrencyPolicy)}
	switch {
	case schedule(j.Spec.Schedule) != p.Schedule:
		return fail("The job does not run at the agreed time.", evidence...)
	case zone != p.TimeZone:
		return fail("The job does not follow the customer's clock, so it shifts an hour in summer or winter.", evidence...)
	case j.Spec.ConcurrencyPolicy != batchv1.ForbidConcurrent:
		return fail("A second run can start while the first one is still busy.", evidence...)
	case j.Spec.Suspend != nil && *j.Spec.Suspend:
		return fail("The job is suspended.", evidence...)
	}
	return pass("The job is planned as agreed.", evidence...)
}

// schedule writes a schedule in one way: numbers for the names of days.
func schedule(s string) string {
	f := strings.Fields(s)
	if len(f) == 5 {
		for i, day := range []string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"} {
			if strings.EqualFold(f[4], day) {
				f[4] = strconv.Itoa(i)
			}
		}
	}
	return strings.Join(f, " ")
}

// cronJobRan passes when the job has done its work once, whoever started it.
func cronJobRan(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ns := t.Scenario.Spec.Workload.Namespace
	return until(ctx, p, func() (verdict, error) {
		jobs, err := t.Kube.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return verdict{}, err
		}
		var evidence []string
		for _, j := range jobs.Items {
			if !slices.ContainsFunc(j.OwnerReferences, func(o metav1.OwnerReference) bool { return o.Kind == "CronJob" && o.Name == p.Name }) {
				continue
			}
			calls := slices.ContainsFunc(j.Spec.Template.Spec.Containers, func(c corev1.Container) bool {
				return strings.Contains(strings.Join(append(c.Command, c.Args...), " "), p.Pattern)
			})
			volume := p.Claim == "" || slices.ContainsFunc(j.Spec.Template.Spec.Volumes, func(v corev1.Volume) bool {
				return v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == p.Claim
			})
			if j.Status.Succeeded > 0 && calls && !volume {
				evidence = append(evidence, "job "+j.Name+" does not use the disk "+p.Claim)
				continue
			}
			if j.Status.Succeeded > 0 && calls {
				return pass("The job has run successfully.", "job "+j.Name)
			}
			if j.Status.Succeeded > 0 {
				evidence = append(evidence, "job "+j.Name+" does not call "+p.Pattern)
			} else {
				evidence = append(evidence, "job "+j.Name+" has not succeeded")
			}
		}
		return fail("The job has not done its work yet. Start it once by hand to be sure.", evidence...)
	})
}

// quantity returns the first of several names for the same limit.
func quantity(list corev1.ResourceList, names ...corev1.ResourceName) *resource.Quantity {
	for _, n := range names {
		if q, ok := list[n]; ok {
			return &q
		}
	}
	return nil
}

// namespaceQuota passes when a namespace cannot use more than agreed.
func namespaceQuota(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	quotas, err := t.Kube.CoreV1().ResourceQuotas(p.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	var evidence []string
	for _, q := range quotas.Items {
		var wrong []string
		for what, limit := range map[string]struct {
			got  *resource.Quantity
			want string
		}{
			"CPU":    {quantity(q.Spec.Hard, corev1.ResourceRequestsCPU, corev1.ResourceCPU), p.CPU},
			"memory": {quantity(q.Spec.Hard, corev1.ResourceRequestsMemory, corev1.ResourceMemory), p.Memory},
			"Pods":   {quantity(q.Spec.Hard, corev1.ResourcePods, "count/pods"), p.Pods},
		} {
			want, err := resource.ParseQuantity(limit.want)
			if err != nil {
				return verdict{}, err
			}
			if limit.got == nil || limit.got.Cmp(want) != 0 {
				wrong = append(wrong, what)
			}
		}
		if len(wrong) == 0 && len(q.Spec.Scopes) == 0 && q.Spec.ScopeSelector == nil {
			return pass("The namespace cannot use more than agreed.", "quota "+q.Name)
		}
		slices.Sort(wrong)
		evidence = append(evidence, "quota "+q.Name+" differs in: "+strings.Join(wrong, ", "))
	}
	return fail("The namespace has no quota with the agreed limits.", append(evidence, "namespace "+p.Namespace)...)
}

// namespaceDefaults passes when Pods without resource settings get sensible ones.
func namespaceDefaults(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	ranges, err := t.Kube.CoreV1().LimitRanges(p.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return verdict{}, err
	}
	for _, r := range ranges.Items {
		for _, l := range r.Spec.Limits {
			complete := l.Type == corev1.LimitTypeContainer
			for _, n := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
				complete = complete && quantity(l.Default, n) != nil && quantity(l.DefaultRequest, n) != nil
			}
			if complete {
				return pass("A Pod without resource settings gets them from the namespace.", "limit range "+r.Name)
			}
		}
	}
	return fail("A Pod without resource settings gets no default request and limit for CPU and memory, so the quota refuses it.", "namespace "+p.Namespace)
}

// podSecurity passes when a namespace refuses Pods with dangerous rights.
func podSecurity(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	n, err := t.Kube.CoreV1().Namespaces().Get(ctx, p.Namespace, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fail("The namespace does not exist yet.", "namespace "+p.Namespace)
	}
	if err != nil {
		return verdict{}, err
	}
	level := orNone(n.Labels["pod-security.kubernetes.io/enforce"])
	if level != "restricted" {
		return fail("The namespace does not enforce the strictest Pod Security Standard.", "enforced: "+level)
	}
	return pass("The namespace refuses Pods with more rights than they need.", "enforced: "+level)
}

// volumeCopy passes when a second Deployment runs on a disk made from a snapshot.
func volumeCopy(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	w := t.Scenario.Spec.Workload
	d, err := t.Kube.AppsV1().Deployments(w.Namespace).Get(ctx, p.Deployment, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return fail("The copy does not exist yet.", "expected Deployment "+p.Deployment)
	}
	if err != nil {
		return verdict{}, err
	}
	source, _, err := t.volumes(ctx)
	if err != nil {
		return verdict{}, err
	}
	used := map[string]bool{}
	for _, v := range source {
		used[v.Claim.Spec.VolumeName] = true
	}
	copies, err := kubernetes.WorkloadVolumes(ctx, t.Kube, w.Namespace, p.Deployment)
	if err != nil {
		return verdict{}, err
	}
	if len(copies) == 0 {
		return fail("The copy does not use a persistent volume claim.", "Deployment "+p.Deployment)
	}
	for _, v := range copies {
		name := "claim " + v.Claim.Name
		from := v.Claim.Spec.DataSource
		switch {
		case from == nil || from.Kind != "VolumeSnapshot":
			return fail("The disk of the copy was not made from a snapshot.", name)
		case v.Claim.Status.Phase != corev1.ClaimBound || v.Volume == nil || used[v.Volume.Name]:
			return fail("The copy has no disk of its own.", name)
		}
	}
	if d.Status.ReadyReplicas < 1 {
		return fail("The copy is not ready.", "Deployment "+p.Deployment)
	}
	return pass("The copy runs on a disk of its own that was made from a snapshot.", "claim "+copies[0].Claim.Name)
}

// diskSnapshot passes while the snapshot itself exists in Azure.
func diskSnapshot(ctx context.Context, t Target, _ catalog.Params) (verdict, error) {
	names, err := azure.DiskSnapshots(ctx, t.Azure, safety.ResourceGroupID(t.Outputs.SubscriptionID, t.Outputs.NodeResourceGroupName))
	if err != nil {
		return verdict{}, err
	}
	if len(names) == 0 {
		return fail("There is no finished disk snapshot in the node resource group.")
	}
	return pass("The disk snapshot exists in Azure.", names...)
}

// secretVolume passes when a folder comes straight from the vault.
func secretVolume(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	d, err := t.workload(ctx)
	if err != nil {
		return verdict{}, err
	}
	for _, v := range d.Spec.Template.Spec.Volumes {
		if v.Name != p.Volume {
			continue
		}
		if v.CSI == nil || v.CSI.Driver != "secrets-store.csi.k8s.io" {
			return fail("The folder with the password does not come from the vault.", "volume "+v.Name)
		}
		if v.CSI.NodePublishSecretRef != nil {
			return fail("The folder is opened with a stored password instead of the application's identity.", "volume "+v.Name)
		}
		return pass("The folder comes straight from the vault.", "SecretProviderClass "+v.CSI.VolumeAttributes["secretProviderClass"])
	}
	return fail("The application no longer has the folder for its password.", "volume "+p.Volume)
}

// zoneSpread passes when the application runs in several availability zones, and must.
func zoneSpread(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	d, err := t.workload(ctx)
	if err != nil {
		return verdict{}, err
	}
	own := labels.Set(d.Spec.Template.Labels)
	matches := func(s *metav1.LabelSelector) bool {
		sel, err := metav1.LabelSelectorAsSelector(s)
		return err == nil && s != nil && sel.Matches(own)
	}
	spec := d.Spec.Template.Spec
	hard := slices.ContainsFunc(spec.TopologySpreadConstraints, func(c corev1.TopologySpreadConstraint) bool {
		return c.TopologyKey == corev1.LabelTopologyZone && c.WhenUnsatisfiable == corev1.DoNotSchedule && matches(c.LabelSelector)
	})
	if a := spec.Affinity; a != nil && a.PodAntiAffinity != nil {
		hard = hard || slices.ContainsFunc(a.PodAntiAffinity.RequiredDuringSchedulingIgnoredDuringExecution, func(c corev1.PodAffinityTerm) bool {
			return c.TopologyKey == corev1.LabelTopologyZone && matches(c.LabelSelector)
		})
	}
	nodes, err := workloadNodes(ctx, t)
	if err != nil {
		return verdict{}, err
	}
	all, err := kubernetes.NodesByName(ctx, t.Kube)
	if err != nil {
		return verdict{}, err
	}
	var zones []string
	for _, n := range nodes {
		// A node outside the zones has a bare number here instead of "region-number".
		if z := all[n][corev1.LabelTopologyZone]; strings.Contains(z, "-") {
			zones = append(zones, z)
		}
	}
	slices.Sort(zones)
	zones = slices.Compact(zones)
	if len(zones) < p.Zones {
		return fail("The application does not run in enough availability zones.", append(zones, fmt.Sprintf("%d of %d zones", len(zones), p.Zones))...)
	}
	if !hard {
		return fail("The replicas are in different zones by chance. Nothing makes Kubernetes keep them there.", zones...)
	}
	return pass("The application runs in several availability zones, and has to.", zones...)
}
