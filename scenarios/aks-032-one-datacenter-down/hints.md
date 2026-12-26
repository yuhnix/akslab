# Hints

## Hint 1

Look at the zone of the existing node: `kubectl get nodes -L topology.kubernetes.io/zone`.
A value without the name of the region means that the node is in no zone in particular. The
zone of a node pool cannot be changed afterwards.

## Hint 2

Two things are needed: nodes in two zones, and a rule for the replicas. `az aks nodepool
add` can spread the nodes of one pool over zones. For the rule, compare what a Pod template
offers for spreading. One version is a wish and another is a demand.

## Hint 3

The rule counts replicas per zone, and the old node counts as a "zone" too. Make sure that
the shop only runs on nodes that are in a real zone. For the maintenance, think of the
object that limits how many Pods may be moved at the same time.
