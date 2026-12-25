# Hints

## Hint 1

Start with the Pods, not with Azure. `kubectl describe pod` and
`kubectl get events` show which phase of starting a container fails, and the
exact error the node received.

## Hint 2

Three identities are easy to confuse here: the identity a workload uses at
runtime, the identity the AKS control plane uses to manage Azure resources, and
the identity the kubelet on each node uses. Which of them is active before a
container has even started?

## Hint 3

Look at how the registry decides who may read from it: its role assignment mode,
and the role assignments that apply to the kubelet's principal. Compare the
object ID you find on the cluster with what the registry's access control lists.
