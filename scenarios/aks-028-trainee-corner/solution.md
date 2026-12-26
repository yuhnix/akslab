# Solution: A Corner for Trainees

## Idea

| Wish | Object |
|---|---|
| Never too much together | a `ResourceQuota` |
| Works without settings | a `LimitRange` with defaults per container |
| No dangerous containers | the label for Pod Security Admission, level `restricted` |

## Steps

```bash
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Namespace
metadata:
  name: trainees
  labels:
    pod-security.kubernetes.io/enforce: restricted
---
apiVersion: v1
kind: ResourceQuota
metadata:
  name: trainees
  namespace: trainees
spec:
  hard:
    requests.cpu: "1"
    requests.memory: 2Gi
    pods: "10"
---
apiVersion: v1
kind: LimitRange
metadata:
  name: defaults
  namespace: trainees
spec:
  limits:
    - type: Container
      defaultRequest:
        cpu: 50m
        memory: 64Mi
      default:
        cpu: 500m
        memory: 256Mi
EOF
```

Try something that is forbidden:

```bash
kubectl -n trainees run test --image=mcr.microsoft.com/azurelinux/base/core:3.0 --privileged -- sleep 60
# Error from server (Forbidden): ... violates PodSecurity "restricted:latest"
```

## Expected state

- The quota, the defaults and the label are in place.
- The web shop did not notice anything.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Only a quota | Every Pod without settings is refused, which is not "just works" |
| Only defaults | A hundred small Pods are still a lot |
| Level `baseline` | Still allows containers that run as root |
| A cluster of their own | Costs money every day and is not the real cluster |

Tell the customer what this does not do. The trainees also need an account with rights in
this namespace only, for example the Azure role "Azure Kubernetes Service RBAC Writer" on
the namespace. And without network policies their Pods can still talk to the web shop.
