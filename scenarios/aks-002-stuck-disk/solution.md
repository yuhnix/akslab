# Solution: Stuck Disk

## Root cause

The storage class `ledger-disk` was written for a cluster with zonal nodes. It has
two properties that do not fit here:

- `allowedTopologies` pins every disk to availability zone 1;
- `volumeBindingMode: Immediate` creates the disk as soon as the claim exists,
  before the scheduler has picked a node.

A zonal disk can only be attached to a VM in the same zone. The nodes of this
cluster are *regional*: they are in no zone at all. The persistent volume therefore
carries a node affinity that no node satisfies.

## Repair

A storage class cannot be changed and neither can the class of an existing claim,
so replace both. The simplest class is the one AKS ships, `managed-csi`: it waits
for the Pod and then creates the disk where that Pod runs.

```bash
kubectl -n akslab-app scale deployment/ledger --replicas=0
kubectl -n akslab-app delete pvc ledger-data
kubectl delete storageclass ledger-disk

kubectl apply -f - <<'EOF'
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: ledger-data
  namespace: akslab-app
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: managed-csi
  resources:
    requests:
      storage: 4Gi
EOF

kubectl -n akslab-app scale deployment/ledger --replicas=1
```

A class of your own with `volumeBindingMode: WaitForFirstConsumer` and without
`allowedTopologies` is just as good.

## Expected state

- The claim is bound to a 4 GiB disk of driver `disk.csi.azure.com`.
- The disk was created after the Pod was scheduled, where the Pod can use it.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Delete only the claim | The next disk is created in zone 1 again |
| `emptyDir` or `hostPath` | The ledger is lost with the Pod or the node |
| Remove the node affinity of the volume | Azure still refuses to attach the disk |
| Add a node in zone 1 | Works for one zone, and pays for a node to serve one disk |

In production you would back up or snapshot the data before replacing a claim. The
reclaim policy here is `Delete`: removing the claim removes the disk.
