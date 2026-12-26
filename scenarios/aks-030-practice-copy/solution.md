# Solution: A Copy to Practice On

## Idea

A disk snapshot in Azure is made in seconds and does not interrupt the application. A new
disk can start from it. Kubernetes asks for both through the disk driver:

`VolumeSnapshotClass` → `VolumeSnapshot` of the claim → new claim with the snapshot as its
source → second Deployment on that claim.

## Steps

```bash
kubectl apply -f - <<'EOF'
apiVersion: snapshot.storage.k8s.io/v1
kind: VolumeSnapshotClass
metadata:
  name: catalog
driver: disk.csi.azure.com
deletionPolicy: Delete
parameters:
  incremental: "true"
---
apiVersion: snapshot.storage.k8s.io/v1
kind: VolumeSnapshot
metadata:
  name: catalog-data
  namespace: akslab-app
spec:
  volumeSnapshotClassName: catalog
  source:
    persistentVolumeClaimName: catalog-data
EOF

kubectl -n akslab-app wait --for=jsonpath='{.status.readyToUse}'=true \
  volumesnapshot/catalog-data --timeout=5m

kubectl apply -f - <<'EOF'
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: catalog-test-data
  namespace: akslab-app
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: managed-csi
  dataSource:
    apiGroup: snapshot.storage.k8s.io
    kind: VolumeSnapshot
    name: catalog-data
  resources:
    requests:
      storage: 4Gi
EOF

kubectl -n akslab-app get deployment catalog -o json | jq '
  .metadata = {name: "catalog-test", namespace: "akslab-app"}
  | .spec.selector.matchLabels = {"app.kubernetes.io/name": "catalog-test"}
  | .spec.template.metadata.labels = {"app.kubernetes.io/name": "catalog-test"}
  | (.spec.template.spec.volumes[] | select(.name == "data") | .persistentVolumeClaim.claimName) = "catalog-test-data"
  | del(.status)' | kubectl apply -f -
```

Compare the two:

```bash
kubectl -n akslab-app logs deployment/catalog --tail=1
kubectl -n akslab-app logs deployment/catalog-test --tail=1
```

## Expected state

- Two Deployments, each with a claim and a disk of its own.
- The snapshot is in the node resource group, and the original claim did not change.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Both Deployments on the same claim | Practising would change the real catalog |
| A new empty disk and `kubectl cp` | Not one moment in time, and slow with real data |
| Clone the claim directly | Quick, but nothing is kept to start again from |

A snapshot of a running application is like pulling the plug: files that were being written
can be half finished. For a database, first let it write everything to disk. And tell the
team that the copy has real data: whoever can see the copy can see that too.
