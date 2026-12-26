package azure

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/safety"
)

const (
	apiResources  = "2024-07-01"
	apiProviders  = "2024-07-01"
	apiSub        = "2022-12-01"
	apiCompute    = "2024-07-01"
	apiSkus       = "2021-07-01"
	apiAKS        = "2025-10-01"
	apiACR        = "2025-11-01"
	apiDefender   = "2024-01-01"
	apiDeployment = "2024-07-01"
)

// Subscription is the enrolled subscription.
type Subscription struct {
	ID       string `json:"subscriptionId"`
	TenantID string `json:"tenantId"`
	Name     string `json:"displayName"`
	State    string `json:"state"`
}

// GetSubscription reads the enrolled subscription and verifies its tenant.
func (c *Client) GetSubscription(ctx context.Context) (Subscription, error) {
	var s Subscription
	if err := c.Do(ctx, http.MethodGet, c.SubscriptionScope(), apiSub, nil, nil, &s); err != nil {
		return s, err
	}
	if !strings.EqualFold(s.TenantID, c.TenantID) {
		return s, fmt.Errorf("subscription belongs to tenant %s, not the enrolled tenant", s.TenantID)
	}
	return s, nil
}

// ResourceGroup is an Azure resource group.
type ResourceGroup struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Location   string            `json:"location"`
	ManagedBy  string            `json:"managedBy"`
	Tags       map[string]string `json:"tags"`
	Properties struct {
		ProvisioningState string `json:"provisioningState"`
	} `json:"properties"`
}

func (c *Client) groupPath(name string) string { return safety.ResourceGroupID(c.SubscriptionID, name) }

// GetResourceGroup returns ErrNotFound if the group is absent.
func (c *Client) GetResourceGroup(ctx context.Context, name string) (*ResourceGroup, error) {
	var g ResourceGroup
	if err := c.Do(ctx, http.MethodGet, c.groupPath(name), apiResources, nil, nil, &g); err != nil {
		return nil, err
	}
	return &g, nil
}

// CreateResourceGroup creates a new group with its tags in one call. It refuses to
// adopt an existing group.
func (c *Client) CreateResourceGroup(ctx context.Context, name, location string, tags map[string]string) error {
	if _, err := c.GetResourceGroup(ctx, name); err == nil {
		return fmt.Errorf("resource group %s already exists", name)
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	return c.Do(ctx, http.MethodPut, c.groupPath(name), apiResources, nil, map[string]any{"location": location, "tags": tags}, nil)
}

// DeleteResourceGroup requests deletion and returns without waiting.
func (c *Client) DeleteResourceGroup(ctx context.Context, name string) error {
	err := c.Do(ctx, http.MethodDelete, c.groupPath(name), apiResources, nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// GenericResource is an entry of a resource inventory.
type GenericResource struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

// ListGroupResources returns every resource in a group.
func (c *Client) ListGroupResources(ctx context.Context, group string) ([]GenericResource, error) {
	return list[GenericResource](ctx, c, c.groupPath(group)+"/resources", apiResources, nil)
}

// ListSessionResources finds resources tagged with a session anywhere in the
// subscription, so leftovers outside the session groups are noticed.
func (c *Client) ListSessionResources(ctx context.Context, sessionID string) ([]GenericResource, error) {
	q := url.Values{"$filter": {fmt.Sprintf("tagName eq '%s' and tagValue eq '%s'", safety.TagSession, sessionID)}}
	return list[GenericResource](ctx, c, c.SubscriptionScope()+"/resources", apiResources, q)
}

// CancelDeployments stops running deployments in a group so that they do not
// recreate resources during deletion.
func (c *Client) CancelDeployments(ctx context.Context, group string) error {
	q := url.Values{"$filter": {"provisioningState eq 'Running'"}}
	running, err := list[GenericResource](ctx, c, c.groupPath(group)+"/providers/Microsoft.Resources/deployments", apiDeployment, q)
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range running {
		err := c.Do(ctx, http.MethodPost, c.groupPath(group)+"/providers/Microsoft.Resources/deployments/"+d.Name+"/cancel", apiDeployment, nil, nil, nil)
		if err != nil && !IsStatus(err, http.StatusConflict, http.StatusNotFound) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ProviderState returns a resource provider's registration state.
func (c *Client) ProviderState(ctx context.Context, namespace string) (string, error) {
	var p struct {
		RegistrationState string `json:"registrationState"`
	}
	err := c.Do(ctx, http.MethodGet, c.SubscriptionScope()+"/providers/"+namespace, apiProviders, nil, nil, &p)
	return p.RegistrationState, err
}

// SkuInfo describes a VM size in a region.
type SkuInfo struct {
	Name         string
	Family       string
	VCPUs        int
	Restrictions []string
}

// VMSku looks up a VM size and any restriction that blocks it for this
// subscription.
func (c *Client) VMSku(ctx context.Context, location, name string) (*SkuInfo, error) {
	type sku struct {
		ResourceType string `json:"resourceType"`
		Name         string `json:"name"`
		Family       string `json:"family"`
		Capabilities []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"capabilities"`
		Restrictions []struct {
			Type       string `json:"type"`
			ReasonCode string `json:"reasonCode"`
		} `json:"restrictions"`
	}
	all, err := list[sku](ctx, c, c.SubscriptionScope()+"/providers/Microsoft.Compute/skus", apiSkus, url.Values{"$filter": {"location eq '" + location + "'"}})
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if s.ResourceType != "virtualMachines" || !strings.EqualFold(s.Name, name) {
			continue
		}
		info := &SkuInfo{Name: s.Name, Family: s.Family}
		for _, cap := range s.Capabilities {
			if cap.Name == "vCPUs" {
				_, _ = fmt.Sscanf(cap.Value, "%d", &info.VCPUs)
			}
		}
		for _, r := range s.Restrictions {
			if r.Type == "Location" { // zone restrictions do not matter: no zones are requested
				info.Restrictions = append(info.Restrictions, r.ReasonCode)
			}
		}
		return info, nil
	}
	return nil, fmt.Errorf("VM size %s is not offered in %s: %w", name, location, ErrNotFound)
}

// Quota is a regional compute limit.
type Quota struct {
	Name           string
	Current, Limit int
}

// Free is the remaining quota.
func (q Quota) Free() int { return q.Limit - q.Current }

// ComputeQuota returns the limits for a VM family and the region total ("cores").
func (c *Client) ComputeQuota(ctx context.Context, location, family string) (familyQuota, total Quota, err error) {
	type usage struct {
		CurrentValue int `json:"currentValue"`
		Limit        int `json:"limit"`
		Name         struct {
			Value string `json:"value"`
		} `json:"name"`
	}
	all, err := list[usage](ctx, c, c.SubscriptionScope()+"/providers/Microsoft.Compute/locations/"+location+"/usages", apiCompute, nil)
	if err != nil {
		return familyQuota, total, err
	}
	for _, u := range all {
		q := Quota{Name: u.Name.Value, Current: u.CurrentValue, Limit: u.Limit}
		if strings.EqualFold(u.Name.Value, family) {
			familyQuota = q
		}
		if strings.EqualFold(u.Name.Value, "cores") {
			total = q
		}
	}
	if familyQuota.Name == "" || total.Name == "" {
		return familyQuota, total, fmt.Errorf("no quota information for %s in %s", family, location)
	}
	return familyQuota, total, nil
}

// KubernetesVersion returns the region's default supported minor version, or the
// newest regularly supported minor below it.
func (c *Client) KubernetesVersion(ctx context.Context, location string, previousMinor bool) (string, error) {
	var body struct {
		Values []struct {
			Version      string `json:"version"`
			IsDefault    bool   `json:"isDefault"`
			IsPreview    bool   `json:"isPreview"`
			Capabilities struct {
				SupportPlan []string `json:"supportPlan"`
			} `json:"capabilities"`
		} `json:"values"`
	}
	if err := c.Do(ctx, http.MethodGet, c.SubscriptionScope()+"/providers/Microsoft.ContainerService/locations/"+location+"/kubernetesVersions", apiAKS, nil, nil, &body); err != nil {
		return "", err
	}
	def := ""
	for _, v := range body.Values {
		if v.IsDefault && !v.IsPreview {
			def = v.Version
		}
	}
	if def == "" {
		return "", fmt.Errorf("no default Kubernetes version in %s", location)
	}
	if !previousMinor {
		return def, nil
	}
	for _, v := range body.Values {
		if Minor(v.Version) == Minor(def)-1 && !v.IsPreview && slices.Contains(v.Capabilities.SupportPlan, "KubernetesOfficial") {
			return v.Version, nil
		}
	}
	return "", fmt.Errorf("%s has no supported Kubernetes version below %s", location, def)
}

// Minor returns the minor number of a Kubernetes version such as 1.36 or 1.36.4,
// or -1.
func Minor(version string) int {
	var major, minor int
	if n, _ := fmt.Sscanf(version, "%d.%d", &major, &minor); n != 2 || major != 1 {
		return -1
	}
	return minor
}

// DefenderForContainers reports whether a paid subscription-wide plan would also
// bill lab clusters.
func (c *Client) DefenderForContainers(ctx context.Context) (bool, error) {
	var p struct {
		Properties struct {
			PricingTier string `json:"pricingTier"`
		} `json:"properties"`
	}
	err := c.Do(ctx, http.MethodGet, c.SubscriptionScope()+"/providers/Microsoft.Security/pricings/Containers", apiDefender, nil, nil, &p)
	return strings.EqualFold(p.Properties.PricingTier, "Standard"), err
}

// AgentPool is the inspected state of a node pool.
type AgentPool struct {
	Name              string            `json:"name"`
	Mode              string            `json:"mode"`
	Count             int               `json:"count"`
	VMSize            string            `json:"vmSize"`
	MaxPods           int               `json:"maxPods"`
	SubnetID          string            `json:"vnetSubnetID"`
	PodSubnetID       string            `json:"podSubnetID"`
	Taints            []string          `json:"nodeTaints"`
	Labels            map[string]string `json:"nodeLabels"`
	AutoScaling       bool              `json:"enableAutoScaling"`
	MinCount          int               `json:"minCount"`
	MaxCount          int               `json:"maxCount"`
	Version           string            `json:"currentOrchestratorVersion"`
	ProvisioningState string            `json:"provisioningState"`
}

// Cluster is the inspected state of an AKS cluster.
type Cluster struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	SKU  struct {
		Tier string `json:"tier"`
	} `json:"sku"`
	Identity struct {
		UserAssigned map[string]struct{} `json:"userAssignedIdentities"`
	} `json:"identity"`
	Properties struct {
		ProvisioningState string `json:"provisioningState"`
		Version           string `json:"currentKubernetesVersion"`
		FQDN              string `json:"fqdn"`
		PrivateFQDN       string `json:"privateFQDN"`
		NodeResourceGroup string `json:"nodeResourceGroup"`
		DisableLocal      bool   `json:"disableLocalAccounts"`
		AAD               struct {
			AzureRBAC bool `json:"enableAzureRBAC"`
		} `json:"aadProfile"`
		OIDC struct {
			IssuerURL string `json:"issuerURL"`
		} `json:"oidcIssuerProfile"`
		API struct {
			Private            bool     `json:"enablePrivateCluster"`
			PublicFQDN         *bool    `json:"enablePrivateClusterPublicFQDN"`
			RunCommandDisabled bool     `json:"disableRunCommand"`
			AuthorizedIPRanges []string `json:"authorizedIPRanges"`
		} `json:"apiServerAccessProfile"`
		Network struct {
			PluginMode   string `json:"networkPluginMode"`
			OutboundType string `json:"outboundType"`
			Advanced     struct {
				Enabled  bool `json:"enabled"`
				Security struct {
					Enabled  bool   `json:"enabled"`
					Policies string `json:"advancedNetworkPolicies"`
				} `json:"security"`
			} `json:"advancedNetworking"`
		} `json:"networkProfile"`
		ServiceMesh struct {
			Mode  string `json:"mode"`
			Istio struct {
				Revisions []string `json:"revisions"`
			} `json:"istio"`
		} `json:"serviceMeshProfile"`
		Monitor struct {
			Metrics struct {
				Enabled bool `json:"enabled"`
			} `json:"metrics"`
		} `json:"azureMonitorProfile"`
		AutoUpgrade struct {
			Channel       string `json:"upgradeChannel"`
			NodeOSChannel string `json:"nodeOSUpgradeChannel"`
		} `json:"autoUpgradeProfile"`
		AgentPools      []AgentPool `json:"agentPoolProfiles"`
		IdentityProfile map[string]struct {
			ObjectID string `json:"objectId"`
			ClientID string `json:"clientId"`
		} `json:"identityProfile"`
		SecurityProfile struct {
			Defender struct {
				SecurityMonitoring struct {
					Enabled bool `json:"enabled"`
				} `json:"securityMonitoring"`
			} `json:"defender"`
		} `json:"securityProfile"`
	} `json:"properties"`
}

// UsesIdentity reports whether the control plane runs as a user-assigned identity.
func (k *Cluster) UsesIdentity(id string) bool {
	for used := range k.Identity.UserAssigned {
		if strings.EqualFold(used, id) {
			return true
		}
	}
	return false
}

// APIHost is the name clients use to reach the Kubernetes API.
func (k *Cluster) APIHost() string {
	if k.Properties.API.Private && k.Properties.PrivateFQDN != "" {
		return k.Properties.PrivateFQDN
	}
	return k.Properties.FQDN
}

// GetCluster reads an AKS cluster.
func (c *Client) GetCluster(ctx context.Context, id string) (*Cluster, error) {
	var k Cluster
	if err := c.Do(ctx, http.MethodGet, id, apiAKS, nil, nil, &k); err != nil {
		return nil, err
	}
	return &k, nil
}

// UserKubeconfig returns the Entra (credential-free) kubeconfig of a cluster.
func (c *Client) UserKubeconfig(ctx context.Context, clusterID string) ([]byte, error) {
	var body struct {
		Kubeconfigs []struct {
			Value []byte `json:"value"` // base64 in JSON
		} `json:"kubeconfigs"`
	}
	if err := c.Do(ctx, http.MethodPost, clusterID+"/listClusterUserCredential", apiAKS, url.Values{"format": {"exec"}}, nil, &body); err != nil {
		return nil, err
	}
	if len(body.Kubeconfigs) == 0 {
		return nil, errors.New("cluster returned no kubeconfig")
	}
	return body.Kubeconfigs[0].Value, nil
}

// Wait sleeps or returns early when the context ends.
func Wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// DeleteResource removes a single resource by ID, tolerating absence.
func (c *Client) DeleteResource(ctx context.Context, id, apiVersion string) error {
	err := c.Do(ctx, http.MethodDelete, id, apiVersion, nil, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
