# Hints

## Hint 1

The log of the web shop shows which half works: `kubectl -n akslab-app logs
deployment/webshop --tail 3`. Status 0 is no connection, 403 is a refused request.

## Hint 2

`kubectl -n akslab-app get ciliumnetworkpolicies` shows whether Cilium accepted each policy,
in the column `VALID`. `kubectl describe` gives the reason when it did not.

## Hint 3

Everything seems right, but the supplier stays at 0? Cilium learns addresses from new DNS
questions. Restart the web shop: `kubectl -n akslab-app rollout restart deployment webshop`.
