# Hints

## Hint 1

Read the scheduler's message in `kubectl describe pod`, and then the node:
`kubectl describe node` shows its taints and labels. Which of the application's
demands does no node meet?

## Hint 2

A label attracts, a taint repels. A Pod needs a selector (or affinity) for the first
and a toleration for the second. Compare what the new pool will have with what the
Deployment already contains.

## Hint 3

Create the pool with `az aks nodepool add`: look at `--mode`, `--labels`,
`--node-taints` and `--enable-cluster-autoscaler`. The autoscaler only adds a node
for a Pod that would fit on a new one, so a missing toleration also stops scaling.
