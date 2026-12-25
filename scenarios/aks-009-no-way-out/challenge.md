# Incident: price synchronization is stuck

**Severity:** 3 | **Approximate duration:** 50 minutes

The cluster was moved behind a central firewall. Nodes are healthy and images are
pulled as before. The new application `price-sync`, however, cannot retrieve its
price list from `https://prices.azure.com`. The same request works from your own
computer.

## Objective

Let the cluster reach `prices.azure.com` over HTTPS, and nothing else that it could
not reach before.

## Constraints

- All outbound traffic of the cluster keeps crossing the firewall.
- Allow one host name, not an address range, a wildcard or a whole category.
- The rule applies to the subnet of the cluster only (`10.20.0.0/24`).
- Keep the application and its image unchanged.

## Done when

- Deployment `price-sync` in namespace `akslab-app` is Ready.
- The firewall policy allows `prices.azure.com` on port 443 and contains no wide rule.
- The outbound type of the cluster, its route table and its default route are
  unchanged.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
Azure Firewall costs money every hour it exists, also when you are not working.
Destroy the session as soon as you are done.
