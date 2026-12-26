# Hints

## Hint 1

There are no Pods, so look one level up. `kubectl -n akslab-app describe replicaset` shows
what happens when Kubernetes tries to create one. Who is being called, and does it still
exist?

## Hint 2

Before the API server stores a new object, it can ask others for their opinion. Those
others are registered in the cluster, outside any namespace. That is why removing the
namespace of a product does not remove everything.

## Hint 3

`kubectl api-resources --api-group=admissionregistration.k8s.io` lists the kinds of
registrations. Look at them one by one. Which one calls the removed product, and what does
it say must happen when nobody answers?
