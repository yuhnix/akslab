# Solution: Nothing New Starts

## Root cause

The security product registered itself with a `ValidatingWebhookConfiguration` named
`akslab-image-guard`: the API server has to ask the service `image-guard` about every new
Pod. The product is gone, but the registration is not part of its namespace and stayed.
Because it says `failurePolicy: Fail`, no answer means no Pod.

Running Pods were not affected, so nobody noticed until the nodes restarted.

```text
Error creating: Internal error occurred: failed calling webhook
"pods.image-guard.akslab.internal": ... service "image-guard" not found
```

## Repair

```bash
kubectl delete validatingwebhookconfiguration akslab-image-guard
kubectl -n akslab-app rollout restart deployment/webshop
```

The restart is only there to save time: Kubernetes tries again by itself, but it waits
longer after every failure.

## Expected state

- Two Ready replicas.
- No registration calls a service that does not exist.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| `failurePolicy: Ignore` | Pods start, but every one of them first waits for an answer that never comes |
| Create an empty service with that name | It cannot answer either |
| Another namespace | Leaves the trap for whoever uses this one next |

AKS protects its own namespaces against this kind of mistake. Yours are not protected. When
you remove a product, also look for what it left outside its namespace: webhooks, cluster
roles and custom resource definitions.
