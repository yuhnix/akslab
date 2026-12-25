# Hints

## Hint 1

`kubectl describe pod` shows that this is not a container problem: the Pod never
reached a node. Read the scheduler's message word for word. Which object does it
say conflicts with the node?

## Hint 2

Look at the persistent volume itself with `kubectl get pv -o yaml`, and compare its
`nodeAffinity` with the topology labels of the node (`kubectl get nodes --show-labels`).

## Hint 3

Something chose the disk's location before anyone knew where the Pod would run.
Compare `kubectl get storageclass ledger-disk -o yaml` with the classes that AKS
ships: `volumeBindingMode` and `allowedTopologies`. Which fields of a storage class
and of a claim can you still change afterwards?
