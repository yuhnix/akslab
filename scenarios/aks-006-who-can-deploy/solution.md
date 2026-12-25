# Solution: Who Can Deploy?

## Design

The cluster uses Entra ID for authentication and *Azure RBAC for Kubernetes* for
authorization. A request that Kubernetes RBAC does not allow is checked against Azure
role assignments with data actions on the cluster. There are four built-in roles:

| Role | In a namespace |
|---|---|
| RBAC Reader | read most objects, no Secrets |
| **RBAC Writer** | read and write most objects, no roles or bindings |
| RBAC Admin | also manage roles and bindings in the namespace |
| RBAC Cluster Admin | everything, everywhere |

Writer is the smallest one that can create Deployments. The namespace limits where.

## Build

```bash
CLUSTER_ID=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query id -o tsv)

az role assignment create --role "Azure Kubernetes Service RBAC Writer" \
  --assignee-object-id "$(az identity show -g "$RESOURCE_GROUP" -n "$IDENTITY" --query principalId -o tsv)" \
  --assignee-principal-type ServicePrincipal \
  --scope "$CLUSTER_ID/namespaces/akslab-app"
```

It takes up to about five minutes before the cluster follows.

## Expected state

- One role assignment, at the scope of the namespace. The Azure Portal does not show
  it on the cluster's access page; use `az role assignment list --scope`.

## Be aware

*RBAC Writer* may read Secrets and may run Pods as any service account in the
namespace. Within the namespace the pipeline is therefore powerful: keep unrelated
workloads out of it. A custom role with only
`Microsoft.ContainerService/managedClusters/apps/deployments/*` data actions is
narrower and is accepted as well.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Writer on the whole cluster | Also covers `kube-system` and every other team |
| RBAC Admin | The pipeline can give itself, or others, more access |
| A `RoleBinding` in the cluster | Works, but the Azure access review does not see it |
| *Contributor* on the cluster | Manages the Azure resource; can turn local accounts back on |
