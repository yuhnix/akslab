# Solution: No Space Left

## Root cause

The claim `orders-data` asked for 1 GiB, and the archive fills it completely. Nothing is
broken: the disk is simply full.

## Repair

The storage class `managed-csi` has `allowVolumeExpansion: true`, so the claim can ask for
more. Kubernetes then enlarges the Azure disk and the file system.

```bash
kubectl -n akslab-app patch pvc orders-data \
  -p '{"spec":{"resources":{"requests":{"storage":"4Gi"}}}}'

kubectl -n akslab-app get pvc orders-data --watch
```

It takes a minute or two before the claim shows its new capacity. If it stays on
`FileSystemResizePending`, restart the application once with
`kubectl -n akslab-app rollout restart deployment/orders`.

Azure bills a Standard SSD per size step. Everything up to 4 GiB is the same step, so
asking for 2 GiB would not be cheaper.

## Expected state

- Claim `orders-data` has a capacity of 4 GiB and is still bound to the same volume.
- `/data/archive` is untouched, and the application is Ready.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Delete the claim and make a larger one | Deletes the disk, and every order with it |
| Remove or shorten the archive | It is the only copy |
| Enlarge the disk in the Azure Portal | Kubernetes does not know about it, and the file system stays small |

A disk can grow but never shrink. In production you would also take a snapshot first, and
set an alert at 80%, so that customers are not the ones who tell you.
