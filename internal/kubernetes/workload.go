package kubernetes

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
)

// PollInterval is the delay between observations. Tests shorten it.
var PollInterval = 5 * time.Second

func sleep(ctx context.Context) error {
	t := time.NewTimer(PollInterval)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// WaitForNodes waits until the expected number of nodes is Ready. Authorization
// errors are retried because the operator's new role assignment needs time.
func WaitForNodes(ctx context.Context, c kubernetes.Interface, want int) error {
	var last error
	for {
		nodes, err := c.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
		if err != nil {
			last = err
		} else {
			ready := 0
			for _, n := range nodes.Items {
				if slices.ContainsFunc(n.Status.Conditions, func(c corev1.NodeCondition) bool {
					return c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue
				}) {
					ready++
				}
			}
			if ready >= want {
				return nil
			}
			last = fmt.Errorf("%d of %d nodes ready", ready, want)
		}
		if err := sleep(ctx); err != nil {
			return fmt.Errorf("cluster is not ready: %w (last observation: %w)", err, last)
		}
	}
}

var placeholder = regexp.MustCompile(`\$\{([^}]*)\}`)

// Render replaces ${name} placeholders from a closed set of verified values.
func Render(manifest []byte, values map[string]string) ([]byte, error) {
	var unknown []string
	out := placeholder.ReplaceAllFunc(manifest, func(m []byte) []byte {
		name := string(m[2 : len(m)-1])
		v, ok := values[name]
		if !ok {
			unknown = append(unknown, name)
		}
		return []byte(v)
	})
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown manifest placeholders: %s", strings.Join(unknown, ", "))
	}
	return out, nil
}

// Objects outside the scenario namespace that a manifest may contain, next to its
// Namespace and StorageClasses.
const (
	dnsNamespace = "kube-system"
	dnsConfig    = "coredns-custom" // AKS reads settings for its DNS service from it
	webhookName  = "akslab-"
)

// Apply creates the objects of a trusted manifest. Only a few kinds are accepted,
// and with a few exceptions only inside the scenario namespace.
func Apply(ctx context.Context, c kubernetes.Interface, manifest []byte, namespace string) error {
	objects, err := Decode(manifest, namespace)
	if err != nil {
		return err
	}
	opts := metav1.CreateOptions{}
	for _, o := range objects {
		var err error
		switch o := o.(type) {
		case *corev1.Namespace:
			_, err = c.CoreV1().Namespaces().Create(ctx, o, opts)
		case *corev1.ServiceAccount:
			_, err = c.CoreV1().ServiceAccounts(namespace).Create(ctx, o, opts)
		case *corev1.ConfigMap:
			if _, err = c.CoreV1().ConfigMaps(o.Namespace).Create(ctx, o, opts); apierrors.IsAlreadyExists(err) && o.Namespace == dnsNamespace {
				err = fillDNSSettings(ctx, c, o.Data) // AKS ships this one, empty
			}
		case *corev1.Service:
			_, err = c.CoreV1().Services(namespace).Create(ctx, o, opts)
		case *corev1.ResourceQuota:
			_, err = c.CoreV1().ResourceQuotas(namespace).Create(ctx, o, opts)
		case *appsv1.Deployment:
			_, err = c.AppsV1().Deployments(namespace).Create(ctx, o, opts)
		case *autoscalingv2.HorizontalPodAutoscaler:
			_, err = c.AutoscalingV2().HorizontalPodAutoscalers(namespace).Create(ctx, o, opts)
		case *corev1.PersistentVolumeClaim:
			_, err = c.CoreV1().PersistentVolumeClaims(namespace).Create(ctx, o, opts)
		case *policyv1.PodDisruptionBudget:
			_, err = c.PolicyV1().PodDisruptionBudgets(namespace).Create(ctx, o, opts)
		case *networkingv1.NetworkPolicy:
			_, err = c.NetworkingV1().NetworkPolicies(namespace).Create(ctx, o, opts)
		case *rbacv1.Role:
			_, err = c.RbacV1().Roles(namespace).Create(ctx, o, opts)
		case *rbacv1.RoleBinding:
			_, err = c.RbacV1().RoleBindings(namespace).Create(ctx, o, opts)
		case *storagev1.StorageClass:
			_, err = c.StorageV1().StorageClasses().Create(ctx, o, opts)
		case *admissionv1.ValidatingWebhookConfiguration:
			if _, err = c.AdmissionregistrationV1().ValidatingWebhookConfigurations().Create(ctx, o, opts); err == nil {
				err = sleep(ctx) // the API server needs a moment before it obeys
			}
		}
		if err != nil && !apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("apply manifest: %w", err)
		}
	}
	return nil
}

// Decode parses a manifest and enforces the kind and namespace restrictions.
func Decode(manifest []byte, namespace string) ([]metav1.Object, error) {
	reader := yaml.NewYAMLReader(bufioReader(manifest))
	var out []metav1.Object
	for {
		doc, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(doc)) == 0 {
			continue
		}
		obj, kind, err := scheme.Codecs.UniversalDeserializer().Decode(doc, nil, nil)
		if err != nil {
			return nil, fmt.Errorf("manifest: %w", err)
		}
		switch o := obj.(type) {
		case *corev1.Namespace:
			if o.Name != namespace {
				return nil, fmt.Errorf("manifest creates namespace %q instead of %q", o.Name, namespace)
			}
			out = append(out, o)
		case *storagev1.StorageClass: // cluster-scoped
			out = append(out, o)
		case *admissionv1.ValidatingWebhookConfiguration:
			if !strings.HasPrefix(o.Name, webhookName) || slices.ContainsFunc(o.Webhooks, func(w admissionv1.ValidatingWebhook) bool { return !onlyNamespace(w.NamespaceSelector, namespace) }) {
				return nil, fmt.Errorf("webhook configuration %q reaches further than namespace %q", o.Name, namespace)
			}
			out = append(out, o)
		case *corev1.ServiceAccount, *corev1.ConfigMap, *corev1.Service, *corev1.ResourceQuota, *corev1.PersistentVolumeClaim, *policyv1.PodDisruptionBudget, *appsv1.Deployment,
			*autoscalingv2.HorizontalPodAutoscaler, *networkingv1.NetworkPolicy, *rbacv1.Role, *rbacv1.RoleBinding:
			m := o.(metav1.Object)
			_, config := o.(*corev1.ConfigMap)
			if m.GetNamespace() != namespace && (!config || m.GetNamespace() != dnsNamespace || m.GetName() != dnsConfig) {
				return nil, fmt.Errorf("manifest object %s/%s is outside namespace %q", kind.Kind, m.GetName(), namespace)
			}
			out = append(out, m)
		default:
			return nil, fmt.Errorf("manifest kind %s is not allowed", kind.Kind)
		}
	}
}

// onlyNamespace reports whether a selector matches one namespace by its name.
func onlyNamespace(s *metav1.LabelSelector, namespace string) bool {
	return s != nil && s.MatchLabels[corev1.LabelMetadataName] == namespace
}

func fillDNSSettings(ctx context.Context, c kubernetes.Interface, data map[string]string) error {
	api := c.CoreV1().ConfigMaps(dnsNamespace)
	cm, err := api.Get(ctx, dnsConfig, metav1.GetOptions{})
	if err != nil {
		return err
	}
	cm.Data = data
	_, err = api.Update(ctx, cm, metav1.UpdateOptions{})
	return err
}

// RestartDNS restarts the DNS service of the cluster, which is how AKS makes it read
// new settings, and waits until every replica is new.
func RestartDNS(ctx context.Context, c kubernetes.Interface) error {
	api := c.AppsV1().Deployments(dnsNamespace)
	patch := fmt.Sprintf(`{"spec":{"template":{"metadata":{"annotations":{"kubectl.kubernetes.io/restartedAt":%q}}}}}`, time.Now().UTC().Format(time.RFC3339))
	if _, err := api.Patch(ctx, "coredns", types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{}); err != nil {
		return fmt.Errorf("restart the DNS service: %w", err)
	}
	for {
		d, err := api.Get(ctx, "coredns", metav1.GetOptions{})
		if err != nil {
			return err
		}
		if st := d.Status; st.ObservedGeneration >= d.Generation && st.UpdatedReplicas == st.Replicas && st.AvailableReplicas == st.Replicas && st.Replicas > 0 {
			return nil
		}
		if err := sleep(ctx); err != nil {
			return fmt.Errorf("the DNS service did not restart: %w", err)
		}
	}
}

// PullStatus classifies why a Pod's image is not running.
type PullStatus int

// Pull outcomes.
const (
	PullUnknown PullStatus = iota
	PullUnauthorized
	PullMissing
	PullOther
)

var (
	missingText      = regexp.MustCompile(`(?i)manifest unknown|manifest for .* not found|name unknown|: not found`)
	unauthorizedText = regexp.MustCompile(`(?i)\b401\b|\b403\b|unauthorized|forbidden|authentication required|failed to authorize|insufficient_scope|access denied`)
)

// ClassifyPullError interprets a kubelet or containerd pull message.
func ClassifyPullError(message string) PullStatus {
	switch {
	case missingText.MatchString(message):
		return PullMissing
	case unauthorizedText.MatchString(message):
		return PullUnauthorized
	case strings.Contains(strings.ToLower(message), "fail"):
		return PullOther
	}
	return PullUnknown
}

// podPullError returns the most telling pull error of a Pod from its container
// status and events.
func podPullError(ctx context.Context, c kubernetes.Interface, pod *corev1.Pod) (PullStatus, string, error) {
	var messages []string
	waiting := false
	for _, s := range pod.Status.ContainerStatuses {
		if w := s.State.Waiting; w != nil && (w.Reason == "ErrImagePull" || w.Reason == "ImagePullBackOff") {
			waiting = true
			messages = append(messages, w.Message)
		}
	}
	if !waiting {
		return PullUnknown, "", nil
	}
	events, err := c.CoreV1().Events(pod.Namespace).List(ctx, metav1.ListOptions{FieldSelector: "involvedObject.name=" + pod.Name})
	if err != nil {
		return PullUnknown, "", err
	}
	for _, e := range events.Items {
		if e.InvolvedObject.Name == pod.Name && e.Reason == "Failed" {
			messages = append(messages, e.Message)
		}
	}
	status, text := PullUnknown, ""
	for _, m := range messages {
		if s := ClassifyPullError(m); s != PullUnknown && (status == PullUnknown || status == PullOther) {
			status, text = s, m
		}
	}
	return status, text, nil
}

// PullFailure inspects the Pods of a Deployment. It reports an outcome only when
// no replica runs and the Pods agree.
func PullFailure(ctx context.Context, c kubernetes.Interface, namespace, deployment string) (PullStatus, string, error) {
	d, err := c.AppsV1().Deployments(namespace).Get(ctx, deployment, metav1.GetOptions{})
	if err != nil {
		return PullUnknown, "", err
	}
	pods, err := podsOf(ctx, c, d)
	if err != nil || len(pods) == 0 {
		return PullUnknown, "", err
	}
	result, text := PullUnknown, ""
	for i, p := range pods {
		s, m, err := podPullError(ctx, c, &p)
		if err != nil {
			return PullUnknown, "", err
		}
		if i == 0 {
			result, text = s, m
		} else if s != result {
			return PullUnknown, "", nil
		}
	}
	return result, text, nil
}

func podsOf(ctx context.Context, c kubernetes.Interface, d *appsv1.Deployment) ([]corev1.Pod, error) {
	sel, err := metav1.LabelSelectorAsSelector(d.Spec.Selector)
	if err != nil {
		return nil, err
	}
	if sel.Empty() {
		sel = labels.Nothing()
	}
	pods, err := c.CoreV1().Pods(d.Namespace).List(ctx, metav1.ListOptions{LabelSelector: sel.String()})
	if err != nil {
		return nil, err
	}
	return pods.Items, nil
}
