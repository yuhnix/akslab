# Solution: The Blind Status Board

## Root cause

The role `status-board` allows exactly what the board needs. The role binding gives that
role to the service account `default`. The board runs as `status-board`, so it got
nothing, and every Pod without an account of its own got access that nobody intended.

```bash
kubectl -n akslab-app auth can-i list pods --as=system:serviceaccount:akslab-app:status-board  # no
kubectl -n akslab-app auth can-i list pods --as=system:serviceaccount:akslab-app:default       # yes
```

## Repair

```bash
kubectl -n akslab-app patch rolebinding status-board --type json \
  -p '[{"op":"replace","path":"/subjects/0/name","value":"status-board"}]'
```

The change works at once. The board tries again every ten seconds.

## Expected state

- The board may list Pods in `akslab-app`, and `default` may not.
- It cannot read secrets, change anything or look in other namespaces.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Bind the role `view` or `edit` | Gives access to far more than Pods |
| A cluster role binding | Gives access in every namespace |
| Run the board as `default` | Then every Pod without an account shares its access |

Azure roles play no part here. They decide what people and pipelines may do; an account
inside the cluster gets its access from Kubernetes roles.
