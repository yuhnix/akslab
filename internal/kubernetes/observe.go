package kubernetes

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
)

// PoolLabel is the node label that names the AKS node pool.
const PoolLabel = "kubernetes.azure.com/agentpool"

// PodEvent returns the newest message with the given event reason on the Pods of a
// Deployment that matches a pattern, or "". An unschedulable Pod also reports the
// scheduler's message in its status, which outlives the event.
func PodEvent(ctx context.Context, c kubernetes.Interface, namespace, deployment, reason string, pattern *regexp.Regexp) (match, last string, err error) {
	pods, err := DeploymentPods(ctx, c, namespace, deployment)
	if err != nil {
		return "", "", err
	}
	note := func(message string) {
		last = message
		if match == "" && pattern.MatchString(message) {
			match = message
		}
	}
	for _, p := range pods {
		for _, cond := range p.Status.Conditions {
			if reason == "FailedScheduling" && cond.Type == corev1.PodScheduled && cond.Status == corev1.ConditionFalse {
				note(cond.Message)
			}
		}
		events, err := c.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{FieldSelector: "involvedObject.name=" + p.Name})
		if err != nil {
			return "", "", err
		}
		for _, e := range events.Items {
			if e.InvolvedObject.Name == p.Name && e.Reason == reason {
				note(e.Message)
			}
		}
	}
	return match, last, nil
}

// DeploymentPods lists the Pods of a Deployment.
func DeploymentPods(ctx context.Context, c kubernetes.Interface, namespace, deployment string) ([]corev1.Pod, error) {
	d, err := c.AppsV1().Deployments(namespace).Get(ctx, deployment, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return podsOf(ctx, c, d)
}

// PodReady reports whether a Pod is Ready and not being deleted.
func PodReady(p corev1.Pod) bool {
	return p.DeletionTimestamp == nil && slices.ContainsFunc(p.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
	})
}

// Original returns the Deployment as the scenario shipped it.
func Original(manifest []byte, namespace, name string) (*appsv1.Deployment, error) {
	objects, err := Decode(manifest, namespace)
	if err != nil {
		return nil, err
	}
	for _, o := range objects {
		if d, ok := o.(*appsv1.Deployment); ok && d.Name == name {
			return d, nil
		}
	}
	return nil, fmt.Errorf("manifest has no Deployment %q", name)
}

// WorkloadChanges lists the parts of a Deployment that decide what the application
// does and how it reports health, and that differ from the original. Placement,
// resources and the claim behind a volume are the learner's to change. So is the kind
// of the volume named free, if any, which another check must then judge.
func WorkloadChanges(original, current *appsv1.Deployment, free string) []string {
	var out []string
	want, got := original.Spec.Template.Spec, current.Spec.Template.Spec
	differs := func(what string, a, b any) {
		if !equality.Semantic.DeepEqual(a, b) {
			out = append(out, what)
		}
	}
	if len(got.InitContainers) != len(want.InitContainers) || len(got.Containers) != len(want.Containers) {
		return []string{"containers were added or removed"}
	}
	for i, w := range want.Containers {
		g := got.Containers[i]
		differs("container name", w.Name, g.Name)
		differs("image", w.Image, g.Image)
		differs("command or arguments", append(w.Command, w.Args...), append(g.Command, g.Args...))
		differs("environment", w.Env, g.Env)
		differs("environment source", w.EnvFrom, g.EnvFrom)
		differs("volume mounts", w.VolumeMounts, g.VolumeMounts)
		differs("readiness probe", probeHandler(w.ReadinessProbe), probeHandler(g.ReadinessProbe))
	}
	differs("service account", want.ServiceAccountName, got.ServiceAccountName)
	differs("host aliases", want.HostAliases, got.HostAliases)
	differs("host network", want.HostNetwork, got.HostNetwork)
	differs("DNS configuration", want.DNSConfig, got.DNSConfig)
	before, after := volumeSources(want.Volumes), volumeSources(got.Volumes)
	delete(before, free)
	delete(after, free)
	differs("volumes", before, after)
	return out
}

func probeHandler(p *corev1.Probe) []string {
	switch {
	case p == nil:
		return nil
	case p.Exec != nil:
		return p.Exec.Command
	case p.HTTPGet != nil:
		return []string{"GET", p.HTTPGet.Path, p.HTTPGet.Port.String()}
	}
	return []string{"other"}
}

// volumeSources summarizes volumes; a claim may be replaced by another claim.
func volumeSources(volumes []corev1.Volume) map[string]string {
	out := map[string]string{}
	for _, v := range volumes {
		switch {
		case v.PersistentVolumeClaim != nil:
			out[v.Name] = "persistent volume claim"
		case v.EmptyDir != nil:
			out[v.Name] = "emptyDir"
		case v.ConfigMap != nil:
			out[v.Name] = "configMap " + v.ConfigMap.Name
		default:
			out[v.Name] = "other"
		}
	}
	return out
}

// Volume is the storage behind one claim of a Deployment.
type Volume struct {
	Name   string // in the Pod
	Claim  corev1.PersistentVolumeClaim
	Volume *corev1.PersistentVolume // nil while unbound
	Class  *storagev1.StorageClass  // nil when it no longer exists
}

// WorkloadVolumes follows the claims a Deployment mounts.
func WorkloadVolumes(ctx context.Context, c kubernetes.Interface, namespace, deployment string) ([]Volume, error) {
	d, err := c.AppsV1().Deployments(namespace).Get(ctx, deployment, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out []Volume
	for _, v := range d.Spec.Template.Spec.Volumes {
		if v.PersistentVolumeClaim == nil {
			continue
		}
		claim, err := c.CoreV1().PersistentVolumeClaims(namespace).Get(ctx, v.PersistentVolumeClaim.ClaimName, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			claim = &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: v.PersistentVolumeClaim.ClaimName}}
			err = nil
		}
		if err != nil {
			return nil, err
		}
		item := Volume{Name: v.Name, Claim: *claim}
		if claim.Spec.VolumeName != "" {
			if item.Volume, err = c.CoreV1().PersistentVolumes().Get(ctx, claim.Spec.VolumeName, metav1.GetOptions{}); err != nil && !apierrors.IsNotFound(err) {
				return nil, err
			} else if err != nil {
				item.Volume = nil
			}
		}
		if claim.Spec.StorageClassName != nil {
			if item.Class, err = c.StorageV1().StorageClasses().Get(ctx, *claim.Spec.StorageClassName, metav1.GetOptions{}); err != nil && !apierrors.IsNotFound(err) {
				return nil, err
			} else if err != nil {
				item.Class = nil
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// ServiceReaches reports whether a port of a Service leads to the Ready Pods of a
// Deployment.
func ServiceReaches(ctx context.Context, c kubernetes.Interface, s *corev1.Service, deployment string, port int32) (bool, error) {
	d, err := c.AppsV1().Deployments(s.Namespace).Get(ctx, deployment, metav1.GetOptions{})
	if err != nil {
		return false, err
	}
	if len(s.Spec.Selector) == 0 || !labels.SelectorFromSet(s.Spec.Selector).Matches(labels.Set(d.Spec.Template.Labels)) || d.Status.ReadyReplicas == 0 {
		return false, nil
	}
	for _, p := range s.Spec.Ports {
		if p.Port != port {
			continue
		}
		target := p.TargetPort
		if target.Type == intstr.Int && target.IntVal == 0 {
			target = intstr.FromInt32(p.Port)
		}
		for _, container := range d.Spec.Template.Spec.Containers {
			for _, cp := range container.Ports {
				if target.Type == intstr.String && target.StrVal == cp.Name || target.Type == intstr.Int && target.IntVal == cp.ContainerPort {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

// Budgets returns the disruption budgets that select the Pods of a Deployment.
func Budgets(ctx context.Context, c kubernetes.Interface, namespace, deployment string) ([]policyv1.PodDisruptionBudget, error) {
	d, err := c.AppsV1().Deployments(namespace).Get(ctx, deployment, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	all, err := c.PolicyV1().PodDisruptionBudgets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var out []policyv1.PodDisruptionBudget
	for _, b := range all.Items {
		sel, err := metav1.LabelSelectorAsSelector(b.Spec.Selector)
		if err == nil && sel.Matches(labels.Set(d.Spec.Template.Labels)) {
			out = append(out, b)
		}
	}
	return out, nil
}

// OpaqueSecrets returns the names of Secrets in a namespace that hold arbitrary
// data. Values are never returned.
func OpaqueSecrets(ctx context.Context, c kubernetes.Interface, namespace string) ([]string, error) {
	secrets, err := c.CoreV1().Secrets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range secrets.Items {
		if s.Type == corev1.SecretTypeOpaque || s.Type == "" {
			out = append(out, s.Name)
		}
	}
	return out, nil
}

// BindingsFor returns the Kubernetes role bindings that name one of the subjects.
func BindingsFor(ctx context.Context, c kubernetes.Interface, namespace string, subjects ...string) ([]string, error) {
	named := func(all []rbacv1.Subject) bool {
		return slices.ContainsFunc(all, func(s rbacv1.Subject) bool {
			return slices.ContainsFunc(subjects, func(want string) bool { return want != "" && strings.EqualFold(want, s.Name) })
		})
	}
	var out []string
	roles, err := c.RbacV1().RoleBindings(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, b := range roles.Items {
		if named(b.Subjects) {
			out = append(out, "rolebinding/"+b.Name)
		}
	}
	cluster, err := c.RbacV1().ClusterRoleBindings().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, b := range cluster.Items {
		if named(b.Subjects) {
			out = append(out, "clusterrolebinding/"+b.Name)
		}
	}
	return out, nil
}

// NodesByName maps every node to its labels.
func NodesByName(ctx context.Context, c kubernetes.Interface) (map[string]map[string]string, error) {
	nodes, err := c.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, n := range nodes.Items {
		out[n.Name] = n.Labels
	}
	return out, nil
}
