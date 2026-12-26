# Incident: new orders are not saved

**Severity:** 1 | **Approximate duration:** 20 minutes

The order system `orders` keeps all orders on a disk in folder `/data`. Since this
morning it cannot save new ones. Customers are waiting.

## Objective

Make the system save orders again, with room to grow.

## Constraints

- The file `/data/archive` holds years of orders and there is no backup. Do not delete,
  shorten or move it.
- Keep the application, its image and its command unchanged.
- The disk must have at least 2 GiB. Up to 4 GiB costs the same.

## Done when

- `orders` in namespace `akslab-app` is Ready.
- It uses the disk it started with, with at least 2 GiB.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
