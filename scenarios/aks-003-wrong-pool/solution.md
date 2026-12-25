# Solution: Wrong Pool

## Design

The system pool carries the taint `CriticalAddonsOnly=true:NoSchedule`, so only
system components run there. Applications get their own pool. Two mechanisms work
together:

- the **label** on the pool and the `nodeSelector` of the application bring the Pods
  to the right nodes;
- the **taint** on the pool and a toleration in the application keep everything
  else away.

## Build

```bash
az aks nodepool add -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER" -n apps \
  --mode User --node-vm-size "$SMALL_NODE_SIZE" \
  --labels workload=apps --node-taints workload=apps:NoSchedule \
  --enable-cluster-autoscaler --min-count 1 --max-count 2 --node-count 1

kubectl -n akslab-app patch deployment reports --type merge -p '
spec:
  template:
    spec:
      tolerations:
        - key: workload
          operator: Equal
          value: apps
          effect: NoSchedule
'
```

The first replica starts on the first node. The second must run on another node, so
it stays Pending until the autoscaler adds one. That takes a few minutes; follow it
with `kubectl get events -A --field-selector reason=TriggeredScaleUp`.

## Expected state

- The system pool is unchanged.
- Pool `apps` has two nodes, each with one replica.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Remove the taint of the system pool, or tolerate it | Applications compete with CoreDNS and other components the whole cluster needs |
| Drop the anti-affinity | Both replicas can share one node and fail together |
| A fixed pool of two nodes | You pay for the second node when nothing needs it |
| Label a node with `kubectl` | The label is gone when the node is replaced |

## The same pool as code

Terraform:

```hcl
resource "azurerm_kubernetes_cluster_node_pool" "apps" {
  name                  = "apps"
  kubernetes_cluster_id = azurerm_kubernetes_cluster.this.id
  mode                  = "User"
  vm_size               = "Standard_D2as_v6"
  auto_scaling_enabled  = true
  min_count             = 1
  max_count             = 2
  node_labels           = { workload = "apps" }
  node_taints           = ["workload=apps:NoSchedule"]
}
```
