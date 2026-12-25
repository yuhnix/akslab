# Solution: The Blocked Upgrade

## Root cause

The disruption budget of the shop says `minAvailable: 2`, and the shop has exactly two
replicas. The number of allowed disruptions is therefore always zero. During an
upgrade AKS evicts Pods from a node before replacing it. The eviction is refused, the
drain times out and the upgrade fails. AKS may already refuse to start it.

## Repair

Allow one Pod at a time to move:

```bash
kubectl -n akslab-app patch pdb storefront --type merge -p '{"spec":{"minAvailable":1}}'
kubectl -n akslab-app get pdb storefront     # ALLOWED DISRUPTIONS is now 1
```

Scaling to three replicas with the budget unchanged works too.

Then find the next minor version and upgrade:

```bash
az aks get-upgrades -g "$RESOURCE_GROUP" -n "$CLUSTER" -o table
az aks upgrade -g "$RESOURCE_GROUP" -n "$CLUSTER" --kubernetes-version <next minor>
```

This upgrades the control plane first and then the node pool. If an earlier attempt
failed, run the same command again after changing the budget.

## Expected state

- Control plane and node pool one minor version higher, state `Succeeded`.
- Budget with at least one required replica and at least one allowed disruption.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Delete the budget | Both replicas may be evicted at the same time |
| A forced upgrade | Ignores every budget in the cluster, not only this one |
| Delete the Pods by hand | Has to be repeated for every node, and is downtime |
| Skip a minor version | AKS does not support that for the control plane |

A budget is a promise in two directions: how much must keep running, and that the rest
may move. Check for budgets with zero allowed disruptions before every upgrade:

```bash
kubectl get pdb -A
```
