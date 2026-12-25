# Solution: Hub-Spoke Platform

## Design

Four things are needed, one for each step of a request:

| Step | What |
|---|---|
| Name | Link the private DNS zone to the network of the cluster |
| Way there | Peering between hub and data network; the route in the cluster's subnet exists |
| Permission | A network rule in the firewall policy |
| Way back | A route in `snet-data` for the cluster's network, to the firewall |

## Build

```bash
id() { az network vnet show -g "$RESOURCE_GROUP" -n "$1" --query id -o tsv; }

# Name
az network private-dns link vnet create -g "$RESOURCE_GROUP" --zone-name "$DNS_ZONE" \
  --name cluster --registration-enabled false --virtual-network "$(id "$VNET")"

# Way there, from both sides
az network vnet peering create -g "$RESOURCE_GROUP" -n hub-to-data --vnet-name "$HUB_VNET" \
  --remote-vnet "$(id "$DATA_VNET")" --allow-vnet-access --allow-forwarded-traffic
az network vnet peering create -g "$RESOURCE_GROUP" -n data-to-hub --vnet-name "$DATA_VNET" \
  --remote-vnet "$(id "$HUB_VNET")" --allow-vnet-access --allow-forwarded-traffic

# Way back
az extension add --name azure-firewall --upgrade
FIREWALL_IP=$(az network firewall show -g "$RESOURCE_GROUP" -n "$FIREWALL" \
  --query 'ipConfigurations[0].privateIPAddress' -o tsv)
az network route-table route create -g "$RESOURCE_GROUP" --route-table-name "$ROUTE_TABLE" \
  -n cluster-network --address-prefix 10.20.0.0/16 \
  --next-hop-type VirtualAppliance --next-hop-ip-address "$FIREWALL_IP"

# Permission
az network firewall policy rule-collection-group create -g "$RESOURCE_GROUP" \
  --policy-name "$FIREWALL_POLICY" --name spokes --priority 300
az network firewall policy rule-collection-group collection add-filter-collection \
  -g "$RESOURCE_GROUP" --policy-name "$FIREWALL_POLICY" \
  --rule-collection-group-name spokes --name cluster-to-data \
  --collection-priority 300 --action Allow \
  --rule-name orders --rule-type NetworkRule --ip-protocols TCP \
  --source-addresses 10.20.0.0/24 --destination-addresses 10.40.0.0/24 --destination-ports 8080
```

## Expected state

- Cluster to data: `10.40.0.0/16` to the firewall. Data to cluster: `10.20.0.0/16` to
  the firewall. Both spokes are peered with the hub only.
- Pods use an overlay network, so the data service sees the address of a node.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Peer the spokes directly | Works, but around the firewall |
| Leave out the route back | The data network has no other path to the cluster, so answers are dropped |
| A rule for all ports or `10.0.0.0/8` | Every new spoke is reachable from this cluster at once |
| `hostAliases` with the address | Breaks when the data service moves |
