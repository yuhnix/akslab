# Solution: After the Move

## Root cause

The network security group on the data subnet has a rule `cluster-to-orders` that lets the
*old* cluster range through, `10.20.100.0/24`. The new nodes are in `10.20.0.0/24`. Their
traffic reaches the last rule, `deny-other-traffic`, and is dropped without an answer.

With Azure CNI Overlay, traffic from a Pod to the network leaves with the address of its
node. The rule must therefore contain the range of the node subnet, not that of the Pods.

## Repair

```bash
RANGE=$(az network vnet subnet show -g "$RESOURCE_GROUP" --vnet-name "$VNET" -n "$SUBNET" \
  --query "addressPrefix || addressPrefixes[0]" -o tsv)

az network nsg rule update -g "$RESOURCE_GROUP" --nsg-name "$SECURITY_GROUP" \
  -n cluster-to-orders --source-address-prefixes "$RANGE"
```

This replaces the old range, so the other department loses its accidental access.

## Expected state

- Traffic from `10.20.0.0/24` to port 8080 is allowed; everything else is still denied.
- `invoices` is Ready within a minute.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Add the new range and keep the old one | Another department can now read the orders |
| Source `VirtualNetwork` or `10.20.0.0/16` | Opens the data to the whole network |
| Remove the security group or the deny rule | The same, for every port |
| The address of the one node | Breaks as soon as a node is added or replaced |

`az network watcher test-ip-flow` tells which rule decides about a connection, without
guessing.
