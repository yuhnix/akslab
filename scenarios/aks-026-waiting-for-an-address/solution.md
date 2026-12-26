# Solution: Waiting for an Address

## Root cause

The control plane of the cluster creates the load balancer with the cluster's managed
identity. That identity has the role Network Contributor on `snet-nodes` only. The Service
asks for an address in `snet-office`, and there the identity may do nothing:

```text
Error syncing load balancer: ... AuthorizationFailed ... does not have authorization to
perform action 'Microsoft.Network/virtualNetworks/subnets/read' over scope .../snet-office
```

## Repair

```bash
PRINCIPAL=$(az identity show -g "$RESOURCE_GROUP" -n "$IDENTITY" --query principalId -o tsv)
SUBNET_ID=$(az network vnet subnet show -g "$RESOURCE_GROUP" --vnet-name "$VNET" \
  -n "$OFFICE_SUBNET" --query id -o tsv)

az role assignment create --role "Network Contributor" --scope "$SUBNET_ID" \
  --assignee-object-id "$PRINCIPAL" --assignee-principal-type ServicePrincipal
```

AKS tries again by itself, at least every five minutes. Follow it with
`kubectl -n akslab-app get service intranet --watch`.

## Expected state

- The Service has an address in `10.20.4.0/24`.
- The identity has rights on subnets of this network and nowhere else.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Remove the annotation with the subnet | The address comes from the node subnet, which the firewall blocks |
| Remove the annotation for internal use | Puts the intranet on the internet |
| Contributor on the resource group | Far more than one subnet needs |
| Give the role to the node identity | Nodes pull images; they do not create load balancers |

A custom role with only `subnets/read` and `subnets/join/action` is even tighter, and is
accepted as well.
