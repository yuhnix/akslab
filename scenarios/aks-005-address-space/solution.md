# Solution: Address Space Pressure

## Root cause

The cluster uses Azure CNI with a *node subnet*: every Pod gets an address from the
same subnet as the nodes, and Azure reserves them per node in advance.

- One node reserves 1 address for itself and 30 for its Pods (`maxPods`): **31**.
- A /26 has 64 addresses, of which Azure keeps 5: **59**.
- One node fits. A second would need 62.

The first node is full at 30 Pods, system Pods included, and no second node can be
added in this subnet.

## Repair

Add a larger subnet to the same virtual network and a node pool that uses it.

```bash
az network vnet subnet create -g "$RESOURCE_GROUP" --vnet-name "$VNET" \
  -n snet-apps --address-prefixes 10.20.4.0/22

az aks nodepool add -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER" -n apps \
  --mode User --node-vm-size "$SMALL_NODE_SIZE" --node-count 1 \
  --vnet-subnet-id "$(az network vnet subnet show -g "$RESOURCE_GROUP" \
      --vnet-name "$VNET" -n snet-apps --query id -o tsv)"
```

The Pending Pods move to the new node by themselves.

## Expected state

- 24 Ready replicas, spread over both pools.
- A /22 has 1019 usable addresses: room for 32 nodes of 31 addresses.

## How to size a subnet

`(nodes + surge nodes) x (maxPods + 1)`, plus 5 for Azure. Count the surge nodes that
an upgrade adds: a subnet that is exactly full cannot be upgraded either.

## Alternatives

| Option | Remark |
|---|---|
| Migrate to Azure CNI Overlay | Usually the better long-term answer: Pods no longer use network addresses. It replaces every node and cannot be undone |
| A subnet per pool for Pods | Reserves addresses more flexibly; needs its own subnet |
| Lower `maxPods` in a new pool | More nodes in the same space, but fewer Pods on each |
| Remove replicas | Hides the problem until the next campaign or upgrade |
