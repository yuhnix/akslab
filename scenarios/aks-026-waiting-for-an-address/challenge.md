# Incident: the intranet has no address

**Severity:** 2 | **Approximate duration:** 45 minutes

The new intranet runs in the cluster. Employees should reach it through a private address
in the subnet `snet-office`, which the company firewall already knows. The Service was
created an hour ago, and its address is still `<pending>`.

## Objective

Give the intranet its private address in `snet-office`.

## Constraints

- The site must not be reachable from the internet.
- The address has to come from `snet-office`; another subnet is blocked by the firewall.
- Give nobody more rights than needed: nothing beyond this virtual network.
- Keep the application unchanged.

## Done when

- The Service `intranet` in namespace `akslab-app` has an address in `snet-office`.
- The application is still Ready.

A change of permissions can take some minutes to have an effect.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
