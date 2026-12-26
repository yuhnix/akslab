# Solution: The Empty Menu Board

## Root cause

The Service `menu` selects Pods with the label `app.kubernetes.io/name=menu-service`.
The Pods have `app.kubernetes.io/name=menu`. Nothing matches, so the Service has no
endpoints. Its name still resolves and it still has an address, but a connection to it is
refused at once: `curl exit 7`.

Kubernetes does not report this as an error. A Service without Pods is allowed.

## Repair

```bash
kubectl -n akslab-app patch service menu \
  -p '{"spec":{"selector":{"app.kubernetes.io/name":"menu"}}}'
```

The screen tries again every ten seconds, so it recovers without a restart.

## Expected state

- `kubectl -n akslab-app get endpointslices` lists two addresses for `menu`.
- `kiosk` is Ready.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Change the labels of the menu Pods | A Deployment refuses this: its selector cannot be changed |
| Give `kiosk` the address of a Pod | That address is gone after the next restart |
| Publish the menu with a load balancer | Costs money and opens the service to everyone, and the selector is still wrong |
