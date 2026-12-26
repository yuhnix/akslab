package azure

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yuhnix/akslab/internal/safety"
)

// API versions of resources that are only inspected.
const (
	apiNetwork   = "2024-05-01"
	apiDNS       = "2024-06-01"
	apiKeyVault  = "2024-11-01"
	apiIdentity  = "2024-11-30"
	apiSnapshots = "2024-03-02"
)

// Reader reads one ARM document. *Client implements it; tests use a map.
type Reader interface {
	Read(ctx context.Context, path, apiVersion string, out any) error
}

// ScriptRunner runs a script on a session VM. *Client implements it.
type ScriptRunner interface {
	RunShell(ctx context.Context, vmID, script string) (string, error)
}

// Read performs a GET.
func (c *Client) Read(ctx context.Context, path, apiVersion string, out any) error {
	return c.Do(ctx, http.MethodGet, path, apiVersion, nil, nil, out)
}

// readList collects a paged collection.
func readList[T any](ctx context.Context, r Reader, path, apiVersion string) ([]T, error) {
	var out []T
	for range 50 {
		var page struct {
			Value    []T    `json:"value"`
			NextLink string `json:"nextLink"`
		}
		if err := r.Read(ctx, path, apiVersion, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Value...)
		if page.NextLink == "" {
			return out, nil
		}
		next, err := url.Parse(page.NextLink)
		if err != nil {
			return nil, err
		}
		path = next.RequestURI() // same host only
	}
	return nil, errors.New("too many result pages")
}

// Vault is the inspected state of a key vault.
type Vault struct {
	ID         string `json:"id"`
	Properties struct {
		RBAC           bool  `json:"enableRbacAuthorization"`
		AccessPolicies []any `json:"accessPolicies"`
	} `json:"properties"`
}

// GetVault reads a key vault.
func GetVault(ctx context.Context, r Reader, id string) (*Vault, error) {
	var v Vault
	return &v, r.Read(ctx, id, apiKeyVault, &v)
}

// FederatedCredential lets an external token act as a managed identity.
type FederatedCredential struct {
	Name       string `json:"name"`
	Properties struct {
		Issuer    string   `json:"issuer"`
		Subject   string   `json:"subject"`
		Audiences []string `json:"audiences"`
	} `json:"properties"`
}

// FederatedCredentials lists the federated credentials of a managed identity.
func FederatedCredentials(ctx context.Context, r Reader, identityID string) ([]FederatedCredential, error) {
	return readList[FederatedCredential](ctx, r, identityID+"/federatedIdentityCredentials", apiIdentity)
}

type reference struct {
	ID string `json:"id"`
}

// Subnet is the inspected state of a subnet.
type Subnet struct {
	ID         string `json:"id"`
	Properties struct {
		AddressPrefix   string     `json:"addressPrefix"`
		AddressPrefixes []string   `json:"addressPrefixes"`
		RouteTable      *reference `json:"routeTable"`
		SecurityGroup   *reference `json:"networkSecurityGroup"`
	} `json:"properties"`
}

// Prefix returns the subnet's first address range.
func (s *Subnet) Prefix() string {
	if s.Properties.AddressPrefix == "" && len(s.Properties.AddressPrefixes) > 0 {
		return s.Properties.AddressPrefixes[0]
	}
	return s.Properties.AddressPrefix
}

// GetSubnet reads a subnet.
func GetSubnet(ctx context.Context, r Reader, id string) (*Subnet, error) {
	var s Subnet
	return &s, r.Read(ctx, id, apiNetwork, &s)
}

// SecurityRule is a rule of a network security group.
type SecurityRule struct {
	Name       string `json:"name"`
	Properties struct {
		Priority         int      `json:"priority"`
		Direction        string   `json:"direction"`
		Access           string   `json:"access"`
		Protocol         string   `json:"protocol"`
		Source           string   `json:"sourceAddressPrefix"`
		Sources          []string `json:"sourceAddressPrefixes"`
		Destination      string   `json:"destinationAddressPrefix"`
		Destinations     []string `json:"destinationAddressPrefixes"`
		DestinationPort  string   `json:"destinationPortRange"`
		DestinationPorts []string `json:"destinationPortRanges"`
	} `json:"properties"`
}

// vnetSpace is what the lab networks use; the tag VirtualNetwork stands for it.
var vnetSpace = netip.MustParsePrefix("10.0.0.0/8")

func addressMatches(one string, more []string, a netip.Addr) bool {
	return slices.ContainsFunc(append([]string{one}, more...), func(s string) bool {
		switch strings.ToLower(s) {
		case "":
			return false
		case "*":
			return true
		case "virtualnetwork":
			return vnetSpace.Contains(a)
		case "internet":
			return !vnetSpace.Contains(a)
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			return p.Contains(a)
		}
		single, err := netip.ParseAddr(s)
		return err == nil && single == a
	})
}

func portMatches(one string, more []string, port int) bool {
	return slices.ContainsFunc(append([]string{one}, more...), func(s string) bool {
		from, to, ranged := strings.Cut(s, "-")
		low, err := strconv.Atoi(from)
		if s == "*" || err != nil {
			return s == "*"
		}
		high := low
		if ranged {
			high, err = strconv.Atoi(to)
		}
		return err == nil && low <= port && port <= high
	})
}

// Admits reports whether inbound TCP traffic passes the rules of a network security
// group, and which rule decides. Without a rule of its own Azure lets the virtual
// network in and nothing else.
func Admits(rules []SecurityRule, from, to netip.Addr, port int) (ok bool, rule string) {
	rules = slices.Clone(rules)
	slices.SortFunc(rules, func(a, b SecurityRule) int { return a.Properties.Priority - b.Properties.Priority })
	for _, r := range rules {
		p := r.Properties
		if strings.EqualFold(p.Direction, "Inbound") && (p.Protocol == "*" || strings.EqualFold(p.Protocol, "Tcp")) &&
			addressMatches(p.Source, p.Sources, from) && addressMatches(p.Destination, p.Destinations, to) && portMatches(p.DestinationPort, p.DestinationPorts, port) {
			return strings.EqualFold(p.Access, "Allow"), r.Name
		}
	}
	return vnetSpace.Contains(from), "the default rules"
}

// SecurityRules returns the rules of a network security group.
func SecurityRules(ctx context.Context, r Reader, id string) ([]SecurityRule, error) {
	var group struct {
		Properties struct {
			Rules []SecurityRule `json:"securityRules"`
		} `json:"properties"`
	}
	err := r.Read(ctx, id, apiNetwork, &group)
	return group.Properties.Rules, err
}

// DiskSnapshots returns the names of the finished disk snapshots in a resource group.
func DiskSnapshots(ctx context.Context, r Reader, groupID string) ([]string, error) {
	type snapshot struct {
		Name       string `json:"name"`
		Properties struct {
			State string `json:"provisioningState"`
		} `json:"properties"`
	}
	all, err := readList[snapshot](ctx, r, groupID+"/providers/Microsoft.Compute/snapshots", apiSnapshots)
	var out []string
	for _, s := range all {
		if s.Properties.State == "Succeeded" {
			out = append(out, s.Name)
		}
	}
	return out, err
}

// Route is one user-defined route.
type Route struct {
	Name       string `json:"name"`
	Properties struct {
		AddressPrefix    string `json:"addressPrefix"`
		NextHopType      string `json:"nextHopType"`
		NextHopIPAddress string `json:"nextHopIpAddress"`
	} `json:"properties"`
}

// SubnetRoutes returns the user-defined routes that apply to a subnet.
func SubnetRoutes(ctx context.Context, r Reader, subnetID string) (*Subnet, []Route, error) {
	s, err := GetSubnet(ctx, r, subnetID)
	if err != nil || s.Properties.RouteTable == nil {
		return s, nil, err
	}
	var table struct {
		Properties struct {
			Routes []Route `json:"routes"`
		} `json:"properties"`
	}
	err = r.Read(ctx, s.Properties.RouteTable.ID, apiNetwork, &table)
	return s, table.Properties.Routes, err
}

// Peering connects a virtual network to another one.
type Peering struct {
	Name       string `json:"name"`
	Properties struct {
		State            string    `json:"peeringState"`
		Remote           reference `json:"remoteVirtualNetwork"`
		AllowForwarded   bool      `json:"allowForwardedTraffic"`
		AllowNetworkPath bool      `json:"allowVirtualNetworkAccess"`
	} `json:"properties"`
}

// To reports whether the peering is a working connection to a network.
func (p Peering) To(vnetID string) bool {
	return strings.EqualFold(p.Properties.Remote.ID, vnetID) && strings.EqualFold(p.Properties.State, "Connected") && p.Properties.AllowNetworkPath
}

// Peerings lists the peerings of a virtual network.
func Peerings(ctx context.Context, r Reader, vnetID string) ([]Peering, error) {
	return readList[Peering](ctx, r, vnetID+"/virtualNetworkPeerings", apiNetwork)
}

// PrivateZones lists the private DNS zones in a resource group.
func PrivateZones(ctx context.Context, r Reader, groupID string) ([]GenericResource, error) {
	return readList[GenericResource](ctx, r, groupID+"/providers/Microsoft.Network/privateDnsZones", apiDNS)
}

// ZoneLinkedTo reports whether a private DNS zone answers in a virtual network.
func ZoneLinkedTo(ctx context.Context, r Reader, zoneID, vnetID string) (bool, error) {
	type link struct {
		Properties struct {
			VirtualNetwork    reference `json:"virtualNetwork"`
			ProvisioningState string    `json:"provisioningState"`
		} `json:"properties"`
	}
	links, err := readList[link](ctx, r, zoneID+"/virtualNetworkLinks", apiDNS)
	for _, l := range links {
		if strings.EqualFold(l.Properties.VirtualNetwork.ID, vnetID) && strings.EqualFold(l.Properties.ProvisioningState, "Succeeded") {
			return true, nil
		}
	}
	return false, err
}

// FirewallRule is an application or network rule of a firewall policy.
type FirewallRule struct {
	Name                 string   `json:"name"`
	RuleType             string   `json:"ruleType"` // ApplicationRule, NetworkRule or NatRule
	SourceAddresses      []string `json:"sourceAddresses"`
	SourceIPGroups       []string `json:"sourceIpGroups"`
	TargetFQDNs          []string `json:"targetFqdns"`
	TargetURLs           []string `json:"targetUrls"`
	WebCategories        []string `json:"webCategories"`
	FQDNTags             []string `json:"fqdnTags"`
	DestinationAddresses []string `json:"destinationAddresses"`
	DestinationFQDNs     []string `json:"destinationFqdns"`
	DestinationIPGroups  []string `json:"destinationIpGroups"`
	DestinationPorts     []string `json:"destinationPorts"`
	IPProtocols          []string `json:"ipProtocols"`
	Protocols            []struct {
		Type string `json:"protocolType"`
		Port int    `json:"port"`
	} `json:"protocols"`
}

// AllowRules lists every rule of a firewall policy that lets traffic through.
func AllowRules(ctx context.Context, r Reader, policyID string) ([]FirewallRule, error) {
	type group struct {
		Properties struct {
			Collections []struct {
				Action struct {
					Type string `json:"type"`
				} `json:"action"`
				Rules []FirewallRule `json:"rules"`
			} `json:"ruleCollections"`
		} `json:"properties"`
	}
	groups, err := readList[group](ctx, r, policyID+"/ruleCollectionGroups", apiNetwork)
	var out []FirewallRule
	for _, g := range groups {
		for _, c := range g.Properties.Collections {
			if !strings.EqualFold(c.Action.Type, "Deny") {
				out = append(out, c.Rules...)
			}
		}
	}
	return out, err
}

// RunShell runs a script on a session VM through the VM agent and returns its
// output. It needs no network path to the VM.
func (c *Client) RunShell(ctx context.Context, vmID, script string) (string, error) {
	var res struct {
		Value []struct {
			Message string `json:"message"`
		} `json:"value"`
	}
	body := map[string]any{"commandId": "RunShellScript", "script": strings.Split(script, "\n")}
	if err := c.LRO(ctx, http.MethodPost, vmID+"/runCommand", apiCompute, body, &res); err != nil {
		return "", err
	}
	if len(res.Value) == 0 {
		return "", errors.New("the VM returned no output")
	}
	return res.Value[0].Message, nil
}

// APIProbe is what a VM saw of the Kubernetes API server.
type APIProbe struct {
	Address string // private address the name resolved to, or ""
	Status  string // HTTP status, or "000" without a connection
}

// Reached reports whether the API server answered on a private address. Without
// credentials that answer is a refusal, which is enough to prove the path.
func (p APIProbe) Reached() bool {
	addr, err := netip.ParseAddr(p.Address)
	return err == nil && addr.IsPrivate() && p.Status != "" && p.Status != "000"
}

var (
	hostName  = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]+$`)
	probeLine = regexp.MustCompile(`akslab-probe address=(\S*) status=(\d*)`)
)

// ProbeAPI asks a VM to resolve and contact the Kubernetes API server.
func ProbeAPI(ctx context.Context, r ScriptRunner, vmID, host string) (APIProbe, error) {
	if !hostName.MatchString(host) {
		return APIProbe{}, fmt.Errorf("unexpected API server name %q", host)
	}
	script := `h=` + host + `
a=$(getent ahostsv4 "$h" | head -n1 | cut -d' ' -f1)
s=$(curl -sk -o /dev/null -m 10 -w '%{http_code}' "https://$h/version")
echo "akslab-probe address=$a status=$s"`
	out, err := r.RunShell(ctx, vmID, script)
	if err != nil {
		return APIProbe{}, err
	}
	m := probeLine.FindStringSubmatch(out)
	if m == nil {
		return APIProbe{}, errors.New("the VM returned no probe result")
	}
	return APIProbe{Address: m[1], Status: m[2]}, nil
}

// ReadCluster reads an AKS cluster through a Reader.
func ReadCluster(ctx context.Context, r Reader, id string) (*Cluster, error) {
	var k Cluster
	return &k, r.Read(ctx, id, apiAKS, &k)
}

// Room is the address space a node pool can still grow into.
type Room struct {
	Usable  int // addresses Azure hands out in the subnet
	Used    int // reserved by every node pool in that subnet
	PerNode int // reserved when this pool gets one more node
}

// Fits reports whether one more node fits.
func (r Room) Fits() bool { return r.Used+r.PerNode <= r.Usable }

// SubnetRoom calculates the room of every node pool that has its own subnet. With
// Azure CNI node subnets each node reserves an address for itself and for every Pod
// it may run; with an overlay only for itself.
func SubnetRoom(ctx context.Context, r Reader, k *Cluster) (map[string]Room, error) {
	perNode := func(p AgentPool) int {
		if strings.EqualFold(k.Properties.Network.PluginMode, "overlay") || p.PodSubnetID != "" {
			return 1
		}
		return p.MaxPods + 1
	}
	used := map[string]int{}
	for _, p := range k.Properties.AgentPools {
		used[strings.ToLower(p.SubnetID)] += p.Count * perNode(p)
	}
	out := map[string]Room{}
	for _, p := range k.Properties.AgentPools {
		if p.SubnetID == "" {
			continue // AKS manages a large network itself
		}
		s, err := GetSubnet(ctx, r, p.SubnetID)
		if err != nil {
			return nil, err
		}
		prefix, err := netip.ParsePrefix(s.Prefix())
		if err != nil || !prefix.Addr().Is4() {
			return nil, fmt.Errorf("subnet %s has no IPv4 range", s.ID)
		}
		out[p.Name] = Room{Usable: 1<<(32-prefix.Bits()) - 5, Used: used[strings.ToLower(p.SubnetID)], PerNode: perNode(p)}
	}
	return out, nil
}

// PutVaultSecret stores a secret through ARM, so the operator needs no data-plane
// role that would have to propagate first.
func (c *Client) PutVaultSecret(ctx context.Context, vaultID, name, value string) error {
	return c.Do(ctx, http.MethodPut, vaultID+"/secrets/"+name, apiKeyVault, nil, map[string]any{"properties": map[string]any{"value": value}}, nil)
}

// PurgeVault removes a soft-deleted vault that belonged to a resource group. A
// vault that is absent, or belonged elsewhere, is left alone.
func (c *Client) PurgeVault(ctx context.Context, location, name, groupID string) error {
	path := c.SubscriptionScope() + "/providers/Microsoft.KeyVault/locations/" + location + "/deletedVaults/" + name
	var deleted struct {
		Properties struct {
			VaultID string `json:"vaultId"`
		} `json:"properties"`
	}
	err := c.Read(ctx, path, apiKeyVault, &deleted)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(strings.ToLower(deleted.Properties.VaultID), strings.ToLower(groupID)+"/") {
		return errors.New("a deleted vault with this name belonged to another resource group")
	}
	return c.LRO(ctx, http.MethodPost, path+"/purge", apiKeyVault, nil, nil)
}

// MaintenanceWindow says when AKS may start a kind of automatic update.
type MaintenanceWindow struct {
	Schedule struct {
		Weekly *struct {
			Interval int    `json:"intervalWeeks"`
			Day      string `json:"dayOfWeek"`
		} `json:"weekly"`
	} `json:"schedule"`
	Hours     int    `json:"durationHours"`
	StartTime string `json:"startTime"`
	UTCOffset string `json:"utcOffset"`
}

// MaintenanceWindows returns the schedules of a cluster by lower-case name.
func MaintenanceWindows(ctx context.Context, r Reader, clusterID string) (map[string]MaintenanceWindow, error) {
	type config struct {
		Name       string `json:"name"`
		Properties struct {
			Window MaintenanceWindow `json:"maintenanceWindow"`
		} `json:"properties"`
	}
	all, err := readList[config](ctx, r, clusterID+"/maintenanceConfigurations", apiAKS)
	out := map[string]MaintenanceWindow{}
	for _, c := range all {
		out[strings.ToLower(c.Name)] = c.Properties.Window
	}
	return out, err
}

// WeekMinute converts a weekly moment to minutes since Sunday 00:00 UTC, so that
// the same moment is equal in every notation. No offset means UTC.
func WeekMinute(day, clock, offset string) (int, error) {
	const week = 7 * 24 * 60
	if offset == "" {
		offset = "+00:00"
	}
	at, err := time.Parse("15:04 -07:00", clock+" "+offset)
	if err != nil {
		return 0, err
	}
	_, east := at.Zone()
	for d := time.Sunday; d <= time.Saturday; d++ {
		if strings.EqualFold(d.String(), day) {
			return (int(d)*24*60 + at.Hour()*60 + at.Minute() - east/60 + week) % week, nil
		}
	}
	return 0, fmt.Errorf("unknown day %q", day)
}

// PublicAddress is a public IP address resource.
type PublicAddress struct {
	Name       string `json:"name"`
	Properties struct {
		Address    string `json:"ipAddress"`
		Allocation string `json:"publicIPAllocationMethod"`
	} `json:"properties"`
}

// PublicAddresses lists the public IP addresses in a resource group.
func PublicAddresses(ctx context.Context, r Reader, groupID string) ([]PublicAddress, error) {
	return readList[PublicAddress](ctx, r, groupID+"/providers/Microsoft.Network/publicIPAddresses", apiNetwork)
}

// IdentityPrincipal returns the object ID of a user-assigned identity.
func IdentityPrincipal(ctx context.Context, r Reader, id string) (string, error) {
	var out struct {
		Properties struct {
			PrincipalID string `json:"principalId"`
		} `json:"properties"`
	}
	err := r.Read(ctx, id, apiIdentity, &out)
	return out.Properties.PrincipalID, err
}

// ManagedGroups lists the resource groups that a service manages for a resource
// below scope, such as the node resource groups of its clusters.
func ManagedGroups(ctx context.Context, r Reader, subscriptionID, scope string) ([]ResourceGroup, error) {
	all, err := readList[ResourceGroup](ctx, r, "/subscriptions/"+subscriptionID+"/resourcegroups", apiResources)
	return slices.DeleteFunc(all, func(g ResourceGroup) bool { return !safety.InScope(g.ManagedBy, scope) }), err
}

// GroupResources lists everything in a resource group.
func GroupResources(ctx context.Context, r Reader, groupID string) ([]GenericResource, error) {
	return readList[GenericResource](ctx, r, groupID+"/resources", apiResources)
}
