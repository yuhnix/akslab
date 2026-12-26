# Solution: One Datacenter Down

## Idea

| Wish | Setting |
|---|---|
| Machines in two datacenters | a node pool with zones 1 and 2, and two nodes |
| Copies must be spread | a topology spread constraint with `DoNotSchedule` |
| Not on the old node | a node selector for the new pool |
| One copy during maintenance | a disruption budget with `minAvailable: 1` |

## Steps

```bash
az aks nodepool add -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER" -n zonal --mode User \
  --zones 1 2 --node-count 2 --node-vm-size "$SMALL_NODE_SIZE"

kubectl get nodes -L topology.kubernetes.io/zone

kubectl apply -f - <<'EOF'
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: webshop
  namespace: akslab-app
spec:
  minAvailable: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: webshop
EOF

kubectl -n akslab-app patch deployment webshop -p '{"spec":{"template":{"spec":{
  "nodeSelector":{"kubernetes.azure.com/agentpool":"zonal"},
  "topologySpreadConstraints":[{
    "maxSkew":1,
    "topologyKey":"topology.kubernetes.io/zone",
    "whenUnsatisfiable":"DoNotSchedule",
    "labelSelector":{"matchLabels":{"app.kubernetes.io/name":"webshop"}},
    "matchLabelKeys":["pod-template-hash"]}]}}}}'
```

`matchLabelKeys` makes Kubernetes count the replicas of the new version by themselves. Without
it, the old replicas count as well during an update, and the new ones can end up together.

## Expected state

- Two nodes with zones such as `westeurope-1` and `westeurope-2`, and a replica on each.
- A budget that requires one replica and allows one disruption.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Two nodes without zones | Azure may put them in the same datacenter |
| `ScheduleAnyway` | A wish; after an update both replicas can be in one zone |
| Spread over `kubernetes.io/hostname` | Different machines, possibly in one building |
| `minAvailable: 2` with two replicas | No node could ever be emptied |

Be honest with the director about three things. When a zone fails, the replica that was there
does not move to the other zone, because the rule forbids it: one replica then has to carry
the shop. The free tier of the control plane has no uptime guarantee. And anything with a
disk or a database needs a plan of its own.
