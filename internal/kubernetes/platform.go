package kubernetes

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
)

// ReplicaFailure returns why Kubernetes refuses to create Pods of a Deployment, or "".
func ReplicaFailure(ctx context.Context, c kubernetes.Interface, namespace, deployment string) (string, error) {
	d, err := c.AppsV1().Deployments(namespace).Get(ctx, deployment, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	for _, cond := range d.Status.Conditions {
		if cond.Type == appsv1.DeploymentReplicaFailure && cond.Status == corev1.ConditionTrue {
			return cond.Message, nil
		}
	}
	return "", nil
}

// OutOfMemory reports whether the kernel ended a container of a Deployment. Some
// runtimes give only the exit code, 128 + SIGKILL.
func OutOfMemory(ctx context.Context, c kubernetes.Interface, namespace, deployment string) (bool, error) {
	pods, err := DeploymentPods(ctx, c, namespace, deployment)
	if err != nil {
		return false, err
	}
	for _, p := range pods {
		for _, s := range p.Status.ContainerStatuses {
			for _, t := range []*corev1.ContainerStateTerminated{s.State.Terminated, s.LastTerminationState.Terminated} {
				if t != nil && (t.Reason == "OOMKilled" || t.ExitCode == 137) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

// ServiceEvent returns the message of a warning on a Service that matches a pattern.
func ServiceEvent(ctx context.Context, c kubernetes.Interface, namespace, service string, pattern *regexp.Regexp) (match, last string, err error) {
	events, err := c.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{FieldSelector: "involvedObject.name=" + service})
	if err != nil {
		return "", "", err
	}
	for _, e := range events.Items {
		if e.InvolvedObject.Kind != "Service" || e.InvolvedObject.Name != service || e.Type != corev1.EventTypeWarning {
			continue
		}
		last = e.Message
		if match == "" && pattern.MatchString(e.Message) {
			match = e.Message
		}
	}
	return match, last, nil
}

// Autoscalers returns the autoscalers of a Deployment.
func Autoscalers(ctx context.Context, c kubernetes.Interface, namespace, deployment string) ([]autoscalingv2.HorizontalPodAutoscaler, error) {
	all, err := c.AutoscalingV2().HorizontalPodAutoscalers(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all.Items, func(h autoscalingv2.HorizontalPodAutoscaler) bool {
		return h.Spec.ScaleTargetRef.Kind != "Deployment" || h.Spec.ScaleTargetRef.Name != deployment
	}), nil
}

// ScalingActive returns whether an autoscaler can calculate, and otherwise why not.
func ScalingActive(h autoscalingv2.HorizontalPodAutoscaler) (bool, string) {
	for _, c := range h.Status.Conditions {
		if c.Type == autoscalingv2.ScalingActive {
			return c.Status == corev1.ConditionTrue, c.Message
		}
	}
	return false, "the autoscaler has not reported anything yet"
}

// May asks the API server whether a service account may do something in a namespace,
// or in all of them when the namespace is empty.
func May(ctx context.Context, c kubernetes.Interface, namespace, account, verb, resource, in string) (bool, error) {
	at := authorizationv1.ResourceAttributes{Namespace: in, Verb: verb}
	resource, at.Name, _ = strings.Cut(resource, ":")
	resource, at.Subresource, _ = strings.Cut(resource, "/")
	at.Resource, at.Group, _ = strings.Cut(resource, ".")
	review := &authorizationv1.SubjectAccessReview{Spec: authorizationv1.SubjectAccessReviewSpec{
		User:               "system:serviceaccount:" + namespace + ":" + account,
		Groups:             []string{"system:serviceaccounts", "system:serviceaccounts:" + namespace, "system:authenticated"},
		ResourceAttributes: &at,
	}}
	got, err := c.AuthorizationV1().SubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
	if err != nil {
		return false, err
	}
	return got.Status.Allowed, nil
}

// DeadWebhooks lists the admission webhooks that judge Pods of a namespace but whose
// Service does not exist.
func DeadWebhooks(ctx context.Context, c kubernetes.Interface, namespace string) ([]string, error) {
	n, err := c.CoreV1().Namespaces().Get(ctx, namespace, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out []string
	judge := func(config, hook string, sel *metav1.LabelSelector, client admissionv1.WebhookClientConfig) error {
		if s, err := metav1.LabelSelectorAsSelector(sel); err != nil || sel != nil && !s.Matches(labels.Set(n.Labels)) || client.Service == nil {
			return err
		}
		_, err := c.CoreV1().Services(client.Service.Namespace).Get(ctx, client.Service.Name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			out = append(out, fmt.Sprintf("%s in %s calls service %s/%s", hook, config, client.Service.Namespace, client.Service.Name))
			return nil
		}
		return err
	}
	validating, err := c.AdmissionregistrationV1().ValidatingWebhookConfigurations().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, v := range validating.Items {
		for _, w := range v.Webhooks {
			if err := judge(v.Name, w.Name, w.NamespaceSelector, w.ClientConfig); err != nil {
				return nil, err
			}
		}
	}
	mutating, err := c.AdmissionregistrationV1().MutatingWebhookConfigurations().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, v := range mutating.Items {
		for _, w := range v.Webhooks {
			if err := judge(v.Name, w.Name, w.NamespaceSelector, w.ClientConfig); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// DNSSettings returns the cluster's own additions to its DNS service, or nothing.
func DNSSettings(ctx context.Context, c kubernetes.Interface) (map[string]string, error) {
	cm, err := c.CoreV1().ConfigMaps(dnsNamespace).Get(ctx, dnsConfig, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return cm.Data, nil
}

// Origin is where network traffic to a Pod comes from.
type Origin struct {
	SameNamespace bool
	Labels        map[string]string
}

// Admits reports whether the network policies of a namespace let traffic through to
// a port of a Deployment's Pods. The policies are additive; without one that selects
// the Pods everything is open.
func Admits(policies []networkingv1.NetworkPolicy, d *appsv1.Deployment, from Origin, port int32) bool {
	target := labels.Set(d.Spec.Template.Labels)
	isolated := false
	for _, p := range policies {
		sel, err := metav1.LabelSelectorAsSelector(&p.Spec.PodSelector)
		if err != nil || !sel.Matches(target) || len(p.Spec.PolicyTypes) > 0 && !slices.Contains(p.Spec.PolicyTypes, networkingv1.PolicyTypeIngress) {
			continue
		}
		isolated = true
		for _, rule := range p.Spec.Ingress {
			if (len(rule.From) == 0 || slices.ContainsFunc(rule.From, func(peer networkingv1.NetworkPolicyPeer) bool { return peerMatches(peer, p.Namespace, from) })) &&
				(len(rule.Ports) == 0 || slices.ContainsFunc(rule.Ports, func(pp networkingv1.NetworkPolicyPort) bool { return policyPortMatches(pp, d, port) })) {
				return true
			}
		}
	}
	return !isolated
}

func peerMatches(peer networkingv1.NetworkPolicyPeer, namespace string, from Origin) bool {
	if peer.IPBlock != nil {
		return false // ranges do not select Pods
	}
	matches := func(s *metav1.LabelSelector, l map[string]string) bool {
		sel, err := metav1.LabelSelectorAsSelector(s)
		return err == nil && sel.Matches(labels.Set(l))
	}
	if peer.NamespaceSelector == nil {
		if !from.SameNamespace {
			return false
		}
	} else {
		ns := map[string]string{corev1.LabelMetadataName: "another-namespace"}
		if from.SameNamespace {
			ns[corev1.LabelMetadataName] = namespace
		}
		if !matches(peer.NamespaceSelector, ns) {
			return false
		}
	}
	return peer.PodSelector == nil || matches(peer.PodSelector, from.Labels)
}

func policyPortMatches(pp networkingv1.NetworkPolicyPort, d *appsv1.Deployment, port int32) bool {
	switch {
	case pp.Protocol != nil && *pp.Protocol != corev1.ProtocolTCP:
		return false
	case pp.Port == nil:
		return true
	case pp.Port.Type == intstr.Int:
		return pp.Port.IntVal == port || pp.EndPort != nil && pp.Port.IntVal <= port && port <= *pp.EndPort
	}
	return slices.ContainsFunc(d.Spec.Template.Spec.Containers, func(c corev1.Container) bool {
		return slices.ContainsFunc(c.Ports, func(cp corev1.ContainerPort) bool { return cp.Name == pp.Port.StrVal && cp.ContainerPort == port })
	})
}

// Shipped returns an object of the scenario's manifests, or an error.
func Shipped[T metav1.Object](manifest []byte, namespace, name string) (T, error) {
	var none T
	objects, err := Decode(manifest, namespace)
	if err != nil {
		return none, err
	}
	for _, o := range objects {
		if typed, ok := o.(T); ok && typed.GetName() == name {
			return typed, nil
		}
	}
	return none, fmt.Errorf("the manifests have no %T %q", none, name)
}

// ShippedDNSEntry returns one entry of the DNS settings in the scenario's manifests.
func ShippedDNSEntry(manifest []byte, namespace, entry string) (string, error) {
	cm, err := Shipped[*corev1.ConfigMap](manifest, namespace, dnsConfig)
	if err != nil {
		return "", err
	}
	return cm.Data[entry], nil
}
