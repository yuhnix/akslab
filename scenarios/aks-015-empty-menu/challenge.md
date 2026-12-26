# Incident: the menu board is empty

**Severity:** 3 | **Approximate duration:** 20 minutes

A restaurant shows its menu on a screen. The application `kiosk` fetches the menu from
the application `menu`, in the same namespace. Since the last release the screen is
empty. The menu team says: "Both our Pods are green, it is not us."

## Objective

Make the screen show the menu again.

## Constraints

- Keep both applications, their images and their settings unchanged.
- `kiosk` keeps using the address `http://menu`.
- The menu is not meant for the outside world: do not publish it.

## Done when

- `kiosk` in namespace `akslab-app` is Ready.
- The name `menu` leads to the running Pods of the menu application.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
