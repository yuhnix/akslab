# Hints

## Hint 1

An upgrade replaces nodes one by one: add a surge node, stop scheduling on an old
node, evict its Pods, replace it. Which Kubernetes object can refuse an eviction?
Look for it before you start.

## Hint 2

`kubectl -n akslab-app get pdb` has a column `ALLOWED DISRUPTIONS`. Work out how it
follows from the budget and the number of healthy replicas.

## Hint 3

There are two honest ways to allow one disruption: a budget that asks for fewer
replicas, or more replicas than the budget asks for. Then find your target with
`az aks get-upgrades`. If an upgrade has already failed, remove the cause and start
the same upgrade again; AKS continues where it stopped.
