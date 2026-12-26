# Hints

## Hint 1

Copying files from one Pod to another works, but it takes long with a real catalog, and the
files change while you copy. Azure can freeze a moment of a whole disk. Kubernetes has
objects to ask for that: `kubectl api-resources --api-group=snapshot.storage.k8s.io`.

## Hint 2

You need three things after each other: a class that says which driver makes the snapshot, a
snapshot of the existing claim, and a new claim that starts from that snapshot. `kubectl
explain pvc.spec.dataSource` shows how the last two are connected.

## Hint 3

The new claim must have the same size as the original or more, and a disk belongs to one
node at a time. For the application, export the existing Deployment and change the name, the
labels and the claim. When you forget the labels, the two applications share their Pods.
