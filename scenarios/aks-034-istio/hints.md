# Hints

## Hint 1

No proxy after the restart? Compare the label with the installed revision: `kubectl get
namespace akslab-app --show-labels` and `kubectl -n aks-istio-system get pods`. They must be
exactly the same, such as `asm-1-30`.

## Hint 2

`kubectl -n akslab-app get
virtualservice,destinationrule,peerauthentication,authorizationpolicy` shows what the mesh
has been told. A subset without matching Pods gives status 503.

## Hint 3

If the web shop gets 403 too, the name in the policy is wrong. The log of the proxy names
the caller: `kubectl -n akslab-app logs deployment/prices-v1 -c istio-proxy --tail 20`.
