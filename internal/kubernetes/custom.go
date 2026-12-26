package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// Client is a connection that can also read the objects of cluster add-ons.
type Client struct {
	kubernetes.Interface
	Custom dynamic.Interface
}

// Kinds that add-ons bring along.
var (
	virtualServices     = schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1", Resource: "virtualservices"}
	destinationRules    = schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1", Resource: "destinationrules"}
	peerAuthentications = schema.GroupVersionResource{Group: "security.istio.io", Version: "v1", Resource: "peerauthentications"}
	authorizations      = schema.GroupVersionResource{Group: "security.istio.io", Version: "v1", Resource: "authorizationpolicies"}
	ciliumPolicies      = schema.GroupVersionResource{Group: "cilium.io", Version: "v2", Resource: "ciliumnetworkpolicies"}
	podMonitors         = schema.GroupVersionResource{Group: "azmonitoring.coreos.com", Version: "v1", Resource: "podmonitors"}
	serviceMonitors     = schema.GroupVersionResource{Group: "azmonitoring.coreos.com", Version: "v1", Resource: "servicemonitors"}
)

// CustomKinds names the list kind of every custom resource, for a simulated cluster.
var CustomKinds = map[schema.GroupVersionResource]string{
	virtualServices: "VirtualServiceList", destinationRules: "DestinationRuleList", peerAuthentications: "PeerAuthenticationList",
	authorizations: "AuthorizationPolicyList", ciliumPolicies: "CiliumNetworkPolicyList", podMonitors: "PodMonitorList", serviceMonitors: "ServiceMonitorList",
}

// Object is a custom object with only the fields of its specification that are used.
type Object[T any] struct {
	metav1.ObjectMeta `json:"metadata"`
	Spec              T `json:"spec"`
}

// custom lists the objects of a kind in a namespace. A cluster without the add-on has
// none.
func custom[T any](ctx context.Context, c kubernetes.Interface, kind schema.GroupVersionResource, namespace string) ([]Object[T], error) {
	client, ok := c.(Client)
	if !ok {
		return nil, errors.New("this connection cannot read custom resources")
	}
	list, err := client.Custom.Resource(kind).Namespace(namespace).List(ctx, metav1.ListOptions{})
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]Object[T], len(list.Items))
	for i, item := range list.Items {
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &out[i]); err != nil {
			return nil, fmt.Errorf("%s %s: %w", kind.Resource, item.GetName(), err)
		}
	}
	return out, nil
}

// VirtualService says where requests for a host go.
type VirtualService struct {
	Hosts    []string `json:"hosts"`
	Gateways []string `json:"gateways"`
	HTTP     []struct {
		Match []map[string]any `json:"match"`
		Route []struct {
			Destination struct {
				Host   string `json:"host"`
				Subset string `json:"subset"`
			} `json:"destination"`
			Weight int32 `json:"weight"`
		} `json:"route"`
	} `json:"http"`
}

// DestinationRule divides the Pods behind a host into subsets.
type DestinationRule struct {
	Host    string `json:"host"`
	Subsets []struct {
		Name   string            `json:"name"`
		Labels map[string]string `json:"labels"`
	} `json:"subsets"`
}

// PeerAuthentication says whether the mesh accepts unencrypted connections.
type PeerAuthentication struct {
	Selector *metav1.LabelSelector `json:"selector"`
	MTLS     struct {
		Mode string `json:"mode"`
	} `json:"mtls"`
	Ports map[string]struct {
		Mode string `json:"mode"`
	} `json:"portLevelMtls"`
}

// AuthorizationPolicy says who may call an application in the mesh.
type AuthorizationPolicy struct {
	Selector *metav1.LabelSelector `json:"selector"`
	Action   string                `json:"action"`
	Rules    []struct {
		From []struct {
			Source struct {
				Principals      []string `json:"principals"`
				ServiceAccounts []string `json:"serviceAccounts"`
			} `json:"source"`
		} `json:"from"`
	} `json:"rules"`
}

// CiliumPolicy is a network policy that also knows names and HTTP.
type CiliumPolicy struct {
	Endpoints *metav1.LabelSelector `json:"endpointSelector"`
	Ingress   []CiliumRule          `json:"ingress"`
	Egress    []CiliumRule          `json:"egress"`
}

// CiliumRule allows traffic from or to somewhere.
type CiliumRule struct {
	FromEndpoints []metav1.LabelSelector `json:"fromEndpoints"`
	FromEntities  []string               `json:"fromEntities"`
	FromCIDR      []string               `json:"fromCIDR"`
	FromCIDRSet   []map[string]any       `json:"fromCIDRSet"`
	ToEndpoints   []metav1.LabelSelector `json:"toEndpoints"`
	ToEntities    []string               `json:"toEntities"`
	ToCIDR        []string               `json:"toCIDR"`
	ToCIDRSet     []map[string]any       `json:"toCIDRSet"`
	ToServices    []map[string]any       `json:"toServices"`
	ToFQDNs       []struct {
		Name    string `json:"matchName"`
		Pattern string `json:"matchPattern"`
	} `json:"toFQDNs"`
	ToPorts []CiliumPorts `json:"toPorts"`
}

// CiliumPorts limits a rule to ports, and to what is said on them.
type CiliumPorts struct {
	Ports []struct {
		Port string `json:"port"`
	} `json:"ports"`
	Rules struct {
		HTTP []struct {
			Method string `json:"method"`
			Path   string `json:"path"`
		} `json:"http"`
		DNS []map[string]any `json:"dns"`
	} `json:"rules"`
}

// Empty reports whether the rule allows nothing and so only closes the direction.
func (r CiliumRule) Empty() bool {
	return len(r.FromEndpoints)+len(r.FromEntities)+len(r.FromCIDR)+len(r.FromCIDRSet)+len(r.ToEndpoints)+len(r.ToEntities)+
		len(r.ToCIDR)+len(r.ToCIDRSet)+len(r.ToServices)+len(r.ToFQDNs)+len(r.ToPorts) == 0
}

// Monitor tells the metrics agent which Pods to read, directly or through a Service.
type Monitor struct {
	Selector         metav1.LabelSelector `json:"selector"`
	PodEndpoints     []MonitorEndpoint    `json:"podMetricsEndpoints"`
	ServiceEndpoints []MonitorEndpoint    `json:"endpoints"`
}

// MonitorEndpoint is where the numbers are.
type MonitorEndpoint struct {
	Port string `json:"port"`
	Path string `json:"path"`
}

// VirtualServices lists the routes in a namespace.
func VirtualServices(ctx context.Context, c kubernetes.Interface, ns string) ([]Object[VirtualService], error) {
	return custom[VirtualService](ctx, c, virtualServices, ns)
}

// DestinationRules lists the subsets in a namespace.
func DestinationRules(ctx context.Context, c kubernetes.Interface, ns string) ([]Object[DestinationRule], error) {
	return custom[DestinationRule](ctx, c, destinationRules, ns)
}

// PeerAuthentications lists the encryption settings in a namespace.
func PeerAuthentications(ctx context.Context, c kubernetes.Interface, ns string) ([]Object[PeerAuthentication], error) {
	return custom[PeerAuthentication](ctx, c, peerAuthentications, ns)
}

// AuthorizationPolicies lists who may call what in a namespace.
func AuthorizationPolicies(ctx context.Context, c kubernetes.Interface, ns string) ([]Object[AuthorizationPolicy], error) {
	return custom[AuthorizationPolicy](ctx, c, authorizations, ns)
}

// CiliumPolicies lists the Cilium policies in a namespace.
func CiliumPolicies(ctx context.Context, c kubernetes.Interface, ns string) ([]Object[CiliumPolicy], error) {
	return custom[CiliumPolicy](ctx, c, ciliumPolicies, ns)
}

// PodMonitors lists the Pod monitors in a namespace.
func PodMonitors(ctx context.Context, c kubernetes.Interface, ns string) ([]Object[Monitor], error) {
	return custom[Monitor](ctx, c, podMonitors, ns)
}

// ServiceMonitors lists the Service monitors in a namespace.
func ServiceMonitors(ctx context.Context, c kubernetes.Interface, ns string) ([]Object[Monitor], error) {
	return custom[Monitor](ctx, c, serviceMonitors, ns)
}

// Selects reports whether a label selector matches Pods with these labels in the
// given namespace. Cilium writes the origin of a label in front of it and has a label
// for the namespace; both are understood. No selector matches everything.
func Selects(sel *metav1.LabelSelector, pod map[string]string, namespace string) bool {
	if sel == nil {
		return true
	}
	plain := sel.DeepCopy()
	plain.MatchLabels = map[string]string{}
	for k, v := range sel.MatchLabels {
		plain.MatchLabels[plainKey(k)] = v
	}
	for i := range plain.MatchExpressions {
		plain.MatchExpressions[i].Key = plainKey(plain.MatchExpressions[i].Key)
	}
	s, err := metav1.LabelSelectorAsSelector(plain)
	return err == nil && s.Matches(labels.Merge(pod, labels.Set{"io.kubernetes.pod.namespace": namespace}))
}

func plainKey(k string) string { return strings.TrimPrefix(strings.TrimPrefix(k, "k8s:"), "any:") }
