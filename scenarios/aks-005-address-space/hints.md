# Hints

## Hint 1

There are two limits here, one behind the other. `kubectl describe pod` on a Pending
Pod names the first one. `kubectl get nodes -o custom-columns=N:.metadata.name,P:.status.allocatable.pods`
shows its size, and it has nothing to do with CPU or memory.

## Hint 2

Then ask why there is no second node. Find out how this cluster hands out Pod
addresses (`az aks show --query networkProfile`), how many addresses one node reserves
in that mode, and how many a /26 has after Azure takes its five.

## Hint 3

The range of a subnet that is in use by a node pool cannot simply be enlarged, and the
Pod limit of an existing pool cannot be raised. But the virtual network is much larger
than this subnet, and a cluster can have node pools in different subnets.
