# Solution: One Folder for All

## Idea

Volume `data` was an `emptyDir`: a folder per Pod that disappears with it. The request
needs a volume with three properties:

- access mode `ReadWriteMany`, which an Azure disk does not offer and Azure Files does;
- a persistent claim, so that it does not belong to one Pod;
- reclaim policy `Retain`. The built-in class `azurefile-csi` has `Delete`: whoever
  deletes the claim deletes the share.

## Steps

```bash
kubectl apply -f - <<'EOF'
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: documents
provisioner: file.csi.azure.com
parameters:
  skuName: Standard_LRS
reclaimPolicy: Retain
allowVolumeExpansion: true
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: documents
  namespace: akslab-app
spec:
  accessModes: [ReadWriteMany]
  storageClassName: documents
  resources:
    requests:
      storage: 5Gi
EOF
kubectl -n akslab-app get pvc documents -w      # Bound within a minute or two

kubectl -n akslab-app patch deployment documents -p \
  '{"spec":{"template":{"spec":{"volumes":[{"name":"data","emptyDir":null,"persistentVolumeClaim":{"claimName":"documents"}}]}}}}'
kubectl -n akslab-app rollout status deployment/documents
kubectl -n akslab-app logs deployment/documents --tail=1
```

Using `azurefile-csi` and then setting `persistentVolumeReclaimPolicy: Retain` on the
persistent volume gives the same result for this one volume.

## Expected state

- One claim, `ReadWriteMany`, bound to a share of `file.csi.azure.com`.
- The volume has reclaim policy `Retain`.
- Two Ready replicas that see each other's documents.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| An Azure disk | Attaches to one node; the second node could not mount it |
| One replica | The customer asked for the same service, not for less of it |
| `azurefile-csi` as it is | Deleting the claim deletes the documents |
| `hostPath` | A folder per node, and the namespace refuses it |

Tell the customer what `Retain` means: a released share stays and is billed until
someone removes it, and it is not a backup. In this lab the storage account is in the
node resource group and disappears with the session.
