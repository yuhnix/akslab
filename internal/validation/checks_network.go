package validation

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/yuhnix/akslab/internal/azure"
	"github.com/yuhnix/akslab/internal/catalog"
	"github.com/yuhnix/akslab/internal/safety"
)

// parseRange accepts an address or a CIDR range; tags and wildcards are refused.
func parseRange(s string) (netip.Prefix, bool) {
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	p, err := netip.ParsePrefix(s)
	return p.Masked(), err == nil
}

// within reports whether every range lies inside the outer range.
func within(ranges []string, outer netip.Prefix) bool {
	return len(ranges) > 0 && !slices.ContainsFunc(ranges, func(s string) bool {
		p, ok := parseRange(s)
		return !ok || p.Bits() < outer.Bits() || !outer.Contains(p.Addr())
	})
}

func covers(ranges []string, inner netip.Prefix) bool {
	return slices.ContainsFunc(ranges, func(s string) bool {
		p, ok := parseRange(s)
		return ok && p.Bits() <= inner.Bits() && p.Contains(inner.Addr())
	})
}

// clusterSubnet returns the range of the subnet the nodes are in.
func (t Target) clusterSubnet(ctx context.Context) (id string, prefix netip.Prefix, err error) {
	k, err := t.cluster(ctx)
	if err != nil {
		return "", prefix, err
	}
	for _, p := range k.Properties.AgentPools {
		if p.SubnetID != "" {
			s, err := azure.GetSubnet(ctx, t.Azure, p.SubnetID)
			if err != nil {
				return "", prefix, err
			}
			prefix, err = netip.ParsePrefix(s.Prefix())
			return p.SubnetID, prefix, err
		}
	}
	return "", prefix, errors.New("the cluster has no subnet of its own")
}

// dnsLinked passes when a private zone answers in a virtual network. Without a zone
// in the parameters it is the zone AKS created for the API server.
func dnsLinked(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	vnet, err := t.Outputs.Resource(p.VNet)
	if err != nil {
		return verdict{}, err
	}
	zoneID := ""
	if p.Zone != "" {
		zone, err := t.Outputs.Resource(p.Zone)
		if err != nil {
			return verdict{}, err
		}
		zoneID = zone.ResourceID
	} else {
		k, err := t.cluster(ctx)
		if err != nil {
			return verdict{}, err
		}
		zones, err := azure.PrivateZones(ctx, t.Azure, safety.ResourceGroupID(t.Outputs.SubscriptionID, t.Outputs.NodeResourceGroupName))
		if err != nil {
			return verdict{}, err
		}
		for _, z := range zones {
			if strings.HasSuffix(strings.ToLower(k.APIHost()), "."+strings.ToLower(z.Name)) {
				zoneID = z.ID
			}
		}
		if zoneID == "" {
			return fail("The private DNS zone of the API server no longer exists.")
		}
	}
	linked, err := azure.ZoneLinkedTo(ctx, t.Azure, zoneID, vnet.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	if !linked {
		return fail("The private DNS zone does not answer in the network that needs it.", "virtual network "+vnet.Name)
	}
	return pass("The private DNS zone answers in the network that needs it.", "virtual network "+vnet.Name)
}

// broadRule explains why a firewall rule allows more than a named purpose needs.
func broadRule(r azure.FirewallRule, sources netip.Prefix) string {
	wild := func(list []string) bool {
		return slices.ContainsFunc(list, func(s string) bool { return strings.Contains(s, "*") })
	}
	switch {
	case !within(r.SourceAddresses, sources) || len(r.SourceIPGroups) > 0:
		return "accepts other sources than the cluster's subnet"
	case wild(r.TargetFQDNs) || wild(r.DestinationFQDNs) || len(r.TargetURLs) > 0 || len(r.WebCategories) > 0:
		return "allows a pattern of destinations"
	case len(r.DestinationIPGroups) > 0 || wild(r.DestinationPorts) || slices.ContainsFunc(r.DestinationPorts, func(p string) bool { return strings.Contains(p, "-") }):
		return "allows a range of ports or destinations"
	}
	for _, d := range r.DestinationAddresses {
		if p, ok := parseRange(d); !ok || p.Bits() < 24 {
			return "allows a wide destination " + d
		}
	}
	return ""
}

// firewallRules returns the allow rules, or a failure if one of them is too wide.
func (t Target) firewallRules(ctx context.Context, p catalog.Params) ([]azure.FirewallRule, *verdict, error) {
	policy, err := t.Outputs.Resource(p.FirewallPolicy)
	if err != nil {
		return nil, nil, err
	}
	_, sources, err := t.clusterSubnet(ctx)
	if err != nil {
		return nil, nil, err
	}
	rules, err := azure.AllowRules(ctx, t.Azure, policy.ResourceID)
	if err != nil {
		return nil, nil, err
	}
	var problems []string
	for _, r := range rules {
		if why := broadRule(r, sources); why != "" {
			problems = append(problems, "rule "+r.Name+" "+why)
		}
	}
	if len(problems) > 0 {
		return nil, &verdict{Fail, "The firewall allows more than is needed.", problems}, nil
	}
	return rules, nil, nil
}

// isPlatformRule recognizes the rule for what AKS itself needs.
func isPlatformRule(r azure.FirewallRule) bool {
	return r.RuleType == "ApplicationRule" && slices.Equal(r.FQDNTags, []string{"AzureKubernetesService"}) && len(r.TargetFQDNs) == 0
}

// applicationRule passes when exactly the needed host is allowed over HTTPS.
func applicationRule(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	rules, bad, err := t.firewallRules(ctx, p)
	if err != nil || bad != nil {
		return orZero(bad), err
	}
	found := ""
	for _, r := range rules {
		if isPlatformRule(r) {
			continue
		}
		https := len(r.Protocols) == 1 && strings.EqualFold(r.Protocols[0].Type, "Https") && r.Protocols[0].Port == 443
		if r.RuleType != "ApplicationRule" || !https || len(r.FQDNTags) > 0 || slices.ContainsFunc(r.TargetFQDNs, func(f string) bool { return !strings.EqualFold(f, p.FQDN) }) {
			return fail("The firewall allows more than the needed host over HTTPS.", "rule "+r.Name)
		}
		if len(r.TargetFQDNs) > 0 {
			found = r.Name
		}
	}
	if found == "" {
		return fail("No firewall rule allows the cluster to reach the needed host over HTTPS by name.")
	}
	return pass("The firewall allows the needed host over HTTPS and nothing else.", "rule "+found)
}

// networkRule passes when the cluster may reach the data service on one port.
func networkRule(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	vm, err := t.Outputs.Resource(p.VM)
	if err != nil {
		return verdict{}, err
	}
	addr, err := netip.ParseAddr(vm.PrivateIP)
	if err != nil {
		return verdict{}, err
	}
	_, sources, err := t.clusterSubnet(ctx)
	if err != nil {
		return verdict{}, err
	}
	rules, bad, err := t.firewallRules(ctx, p)
	if err != nil || bad != nil {
		return orZero(bad), err
	}
	port := strconv.Itoa(p.Port)
	target := netip.PrefixFrom(addr, addr.BitLen())
	found := ""
	for _, r := range rules {
		if isPlatformRule(r) {
			continue
		}
		tcp := len(r.IPProtocols) == 1 && strings.EqualFold(r.IPProtocols[0], "TCP")
		if r.RuleType != "NetworkRule" || !covers(r.DestinationAddresses, target) || !slices.Equal(r.DestinationPorts, []string{port}) || !tcp {
			return fail("The firewall allows more than the TCP port of the data service.", "rule "+r.Name)
		}
		if covers(r.SourceAddresses, sources) {
			found = r.Name
		}
	}
	if found == "" {
		return fail("No firewall rule allows the whole cluster subnet to reach the data service.")
	}
	return pass("The firewall allows the cluster to reach the data service on its port only.", "rule "+found)
}

// nextHop returns the most specific user-defined route for an address.
func nextHop(routes []azure.Route, dest netip.Addr) *azure.Route {
	var best *azure.Route
	bits := -1
	for i, r := range routes {
		if p, err := netip.ParsePrefix(r.Properties.AddressPrefix); err == nil && p.Contains(dest) && p.Bits() > bits {
			best, bits = &routes[i], p.Bits()
		}
	}
	return best
}

func through(r *azure.Route, ip string) bool {
	return r != nil && strings.EqualFold(r.Properties.NextHopType, "VirtualAppliance") && r.Properties.NextHopIPAddress == ip
}

// egressPath passes while all traffic to the internet still crosses the firewall.
func egressPath(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	fw, err := t.Outputs.Resource(p.Firewall)
	if err != nil {
		return verdict{}, err
	}
	subnet, err := t.Outputs.Resource(p.Subnet)
	if err != nil {
		return verdict{}, err
	}
	k, err := t.cluster(ctx)
	if err != nil {
		return verdict{}, err
	}
	if !strings.EqualFold(k.Properties.Network.OutboundType, "userDefinedRouting") {
		return fail("The cluster no longer sends its outbound traffic through the route table.", "outbound type "+k.Properties.Network.OutboundType)
	}
	for _, pool := range k.Properties.AgentPools {
		if !strings.EqualFold(pool.SubnetID, subnet.ResourceID) {
			return fail("A node pool was placed outside the controlled subnet.", "node pool "+pool.Name)
		}
	}
	_, routes, err := azure.SubnetRoutes(ctx, t.Azure, subnet.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	def := false
	for _, r := range routes {
		if r.Properties.AddressPrefix == "0.0.0.0/0" && through(&r, fw.PrivateIP) {
			def = true
		} else if !strings.EqualFold(r.Properties.NextHopType, "VnetLocal") && !strings.EqualFold(r.Properties.NextHopType, "None") && !through(&r, fw.PrivateIP) {
			return fail("A route lets traffic pass around the firewall.", "route "+r.Name)
		}
	}
	if !def {
		return fail("The default route of the cluster's subnet no longer leads to the firewall.")
	}
	return pass("All outbound traffic still crosses the firewall.")
}

// transit passes when the cluster and the data network are connected through the
// hub's firewall in both directions, and not directly.
func transit(ctx context.Context, t Target, p catalog.Params) (verdict, error) {
	res := t.Outputs.Resources
	hub, data, subnet, vm, fw := res[p.Hub], res[p.VNet], res[p.Subnet], res[p.VM], res[p.Firewall]
	for _, key := range p.ResourceKeys() {
		if _, err := t.Outputs.Resource(key); err != nil {
			return verdict{}, err
		}
	}
	target, err := netip.ParseAddr(vm.PrivateIP)
	if err != nil {
		return verdict{}, err
	}
	aksSubnet, aksRange, err := t.clusterSubnet(ctx)
	if err != nil {
		return verdict{}, err
	}
	fromHub, err := azure.Peerings(ctx, t.Azure, hub.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	fromData, err := azure.Peerings(ctx, t.Azure, data.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	out, back := false, false
	for _, peer := range fromHub {
		out = out || peer.To(data.ResourceID)
	}
	for _, peer := range fromData {
		if !strings.EqualFold(peer.Properties.Remote.ID, hub.ResourceID) {
			return fail("The data network is connected to something other than the hub.", "peering "+peer.Name)
		}
		back = back || peer.To(hub.ResourceID) && peer.Properties.AllowForwarded
	}
	if !out || !back {
		return fail("The hub and the data network are not fully connected for traffic that the firewall forwards.")
	}
	_, there, err := azure.SubnetRoutes(ctx, t.Azure, aksSubnet)
	if err != nil {
		return verdict{}, err
	}
	_, home, err := azure.SubnetRoutes(ctx, t.Azure, subnet.ResourceID)
	if err != nil {
		return verdict{}, err
	}
	if !through(nextHop(there, target), fw.PrivateIP) {
		return fail("Traffic from the cluster to the data network does not go through the firewall.")
	}
	if !through(nextHop(home, aksRange.Addr()), fw.PrivateIP) {
		return fail("Traffic from the data network back to the cluster does not go through the firewall.")
	}
	return pass("The cluster and the data network are connected through the hub's firewall in both directions.")
}
