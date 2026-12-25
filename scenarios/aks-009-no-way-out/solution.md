# Solution: No Way Out

## Root cause

The cluster has outbound type `userDefinedRouting`: AKS creates no outbound path of its
own and relies on the route table of the subnet. The default route there leads to Azure
Firewall. Its policy contains one rule, with the FQDN tag `AzureKubernetesService`,
which covers what AKS itself needs, such as the API server and the Microsoft Container
Registry. Everything else is refused, including `prices.azure.com`.

## Repair

Add an application rule. It matches the host name that the client sends when it sets up
TLS, so it keeps working when the addresses behind the name change.

```bash
az extension add --name azure-firewall --upgrade

az network firewall policy rule-collection-group create -g "$RESOURCE_GROUP" \
  --policy-name "$FIREWALL_POLICY" --name applications --priority 300

az network firewall policy rule-collection-group collection add-filter-collection \
  -g "$RESOURCE_GROUP" --policy-name "$FIREWALL_POLICY" \
  --rule-collection-group-name applications --name price-sync \
  --collection-priority 300 --action Allow \
  --rule-name retail-prices --rule-type ApplicationRule \
  --source-addresses 10.20.0.0/24 --protocols Https=443 --target-fqdns prices.azure.com
```

## Expected state

- One extra rule: this subnet, this host, HTTPS on port 443.
- Routes and outbound type unchanged.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Allow `*` or `*.azure.com` | Any data can leave to any of those hosts |
| A network rule for the current addresses | Breaks when they change, and also opens other sites on them |
| A route around the firewall, or outbound type `loadBalancer` | No control and no log of outbound traffic |

In production, send the firewall logs to a Log Analytics workspace: the table
`AZFWApplicationRule` shows refused requests by name, which saves the guessing. This lab
leaves that out because of its cost.
