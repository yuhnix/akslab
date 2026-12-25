# Incident: application fails to start after migration to Azure Container Registry

**Severity:** 2 | **Approximate duration:** 25 minutes

The platform team moved the inventory application to a private container
registry. New Pods are not becoming Ready even though the AKS nodes are healthy.
The current workload image and registry repository are correct.

## Objective

Restore the application using the existing AKS and ACR environment.

## Constraints

- The workload must keep using the private registry and its current image.
- Do not enable the registry admin user or anonymous pull.
- Do not add image pull secrets.
- Do not switch to a public image.
- Do not grant broad permissions.
- Do not recreate the cluster or introduce additional nodes.

## Done when

- Deployment `inventory-api` in namespace `akslab-app` has all replicas Ready.
- A new Pod can pull the private image from the registry.
- Registry authentication is still secure.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate. Azure permission changes can take a few minutes to
take effect.
