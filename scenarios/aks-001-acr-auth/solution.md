# Solution: The Forbidden Registry

## Root cause

Container images are pulled by the **kubelet** on each node, before any container
runs. On AKS the kubelet authenticates to Azure Container Registry with the
cluster's *kubelet managed identity*. That identity has no role on the registry,
so the registry refuses the pull and the Pods stay in `ImagePullBackOff`.

It is not the control-plane identity (which manages load balancers, disks and so
on) and not a workload identity (which only exists inside a running Pod).

## Repair

Grant the kubelet identity `AcrPull`, scoped to this registry only. Use the
identity's **object ID**, not its client ID. `akslab context` prints the resource
group, cluster and registry names.

```bash
KUBELET_OBJECT_ID=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" \
  --query identityProfile.kubeletidentity.objectId -o tsv)
ACR_RESOURCE_ID=$(az acr show -g "$RESOURCE_GROUP" -n "$REGISTRY" --query id -o tsv)

az role assignment create \
  --assignee-object-id "$KUBELET_OBJECT_ID" \
  --assignee-principal-type ServicePrincipal \
  --role AcrPull \
  --scope "$ACR_RESOURCE_ID"
```

`az aks update --attach-acr` creates the same role assignment.

Role assignments take a few minutes to propagate. Kubernetes retries by itself;
to skip the back-off, replace the failed Pods:

```bash
kubectl -n akslab-app rollout restart deployment/inventory-api
```

## Expected state

- One `AcrPull` assignment for the kubelet identity at the registry scope.
- Admin user and anonymous pull still disabled, no image pull secrets.
- Two Ready replicas running the unchanged, digest-pinned private image.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Admin user or image pull secret | A shared, long-lived credential to store and rotate |
| Anonymous pull or a public image | Removes access control from a private artifact |
| `Contributor`, `AcrPush` or a resource-group-wide grant | Every node could modify images or unrelated resources |

## The same fix as code

Terraform:

```hcl
resource "azurerm_role_assignment" "kubelet_acr_pull" {
  scope                = azurerm_container_registry.this.id
  role_definition_name = "AcrPull"
  principal_id         = azurerm_kubernetes_cluster.this.kubelet_identity[0].object_id
  principal_type       = "ServicePrincipal"
}
```

Bicep:

```bicep
var acrPull = subscriptionResourceId('Microsoft.Authorization/roleDefinitions', '7f951dda-4ed3-4680-a7ca-43fe172d538d')

resource kubeletAcrPull 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(acr.id, aks.id, acrPull)
  scope: acr
  properties: {
    roleDefinitionId: acrPull
    principalId: aks.properties.identityProfile.kubeletidentity.objectId
    principalType: 'ServicePrincipal'
  }
}
```

This applies to registries in the classic registry-level RBAC mode, as used here.
Registries that use ABAC repository permissions need a repository reader role
instead.
