# Hints

## Hint 1

HTTP 401 means "I do not know you", 403 means "I know you, and no". Which one does
the agent get? Decide from that whether you need to look at the sign-in at all.

## Hint 2

Find out who decides about Kubernetes permissions in this cluster:
`az aks show --query aadProfile`. Then look at the built-in roles whose name starts
with *Azure Kubernetes Service RBAC*, and at what each may do with role bindings.
Do not confuse them with roles that manage the cluster resource in Azure.

## Hint 3

The scope of an Azure role assignment can be finer than a resource. For AKS you can
append `/namespaces/<name>` to the resource ID of the cluster.
