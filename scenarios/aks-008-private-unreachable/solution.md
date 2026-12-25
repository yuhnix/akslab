# Solution: Private and Unreachable

## Root cause

With a private cluster the API server gets a private endpoint in the subnet of the
nodes. Its name is a record in a *private DNS zone* that AKS creates in the node
resource group. AKS links that zone to the network of the cluster and to no other.

The peering lets the management VM reach the address, but the VM cannot resolve the
name: its network is not linked to the zone. Peering does not share DNS.

## Repair

Link the zone to the management network:

```bash
ZONE=$(az network private-dns zone list -g "$NODE_RESOURCE_GROUP" --query "[0].name" -o tsv)

az network private-dns link vnet create -g "$NODE_RESOURCE_GROUP" \
  --zone-name "$ZONE" --name management --registration-enabled false \
  --virtual-network "$(az network vnet show -g "$RESOURCE_GROUP" -n "$MANAGEMENT_VNET" --query id -o tsv)"
```

Test it from the VM:

```bash
FQDN=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query privateFqdn -o tsv)
az vm run-command invoke -g "$RESOURCE_GROUP" -n "$MANAGEMENT_VM" --command-id RunShellScript \
  --scripts "getent hosts $FQDN; curl -sk -o /dev/null -w '%{http_code}\n' https://$FQDN/version" \
  --query 'value[0].message' -o tsv
```

HTTP 401 is a good answer here: it comes from the API server.

## Expected state

- The zone has two links: the network of the cluster and the management network.
- The API server is still private, without a public name.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| An entry in `/etc/hosts` | One machine only, and wrong as soon as the address changes |
| A public DNS name or endpoint | Gives up the requirement |
| `az aks command invoke` | Access to the cluster around the network controls |

In a larger environment you create the zone yourself, link it to the hub and pass it to
AKS (`--private-dns-zone <id>`), or let a central DNS resolver forward the queries.
