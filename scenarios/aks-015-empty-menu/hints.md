# Hints

## Hint 1

`kubectl -n akslab-app describe pod -l app.kubernetes.io/name=kiosk` shows what the
screen reports about itself. The address is found, but nobody answers. Look at what is
between the two applications.

## Hint 2

A Service does not know Deployments. It keeps a list of Pod addresses. Look at that list
with `kubectl -n akslab-app get endpointslices`. What do you see for `menu`?

## Hint 3

How does a Service decide which Pods are on its list? Compare what the Service asks for
(`kubectl -n akslab-app describe service menu`) with what the Pods have
(`kubectl -n akslab-app get pods --show-labels`).
