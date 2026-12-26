# Solution: The Silent Tills

## Root cause

The policy `allow-tills` has two mistakes:

- it lets Pods with the label `app: tills` through, but the tills have
  `app.kubernetes.io/name: tills`;
- it opens port 80. That is the port of the Service. The policy is applied at the Pod,
  after the Service has translated the port, and the Pod listens on 8080.

Traffic that no policy allows is dropped without an answer, so the call ends in a timeout:
`curl exit 28`.

## Repair

```bash
kubectl apply -f - <<'EOF'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: allow-tills
  namespace: akslab-app
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: stock
  policyTypes: [Ingress]
  ingress:
    - from:
        - podSelector:
            matchLabels:
              app.kubernetes.io/name: tills
      ports:
        - protocol: TCP
          port: 8080
EOF
```

A second policy with the right rule also works: policies only add permissions.

## Expected state

- `tills` is Ready.
- `default-deny` is unchanged, and a Pod with other labels still gets no answer.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Delete `default-deny` | Opens every application in the namespace |
| `from: [{podSelector: {}}]` | Lets every Pod in the namespace through |
| A rule without `from` | Lets the whole cluster through |
| Change the labels of the tills | The next deployment puts the old labels back |

A network policy only works when something enforces it. This cluster uses Azure CNI powered
by Cilium. On a cluster without a policy engine, the same objects exist and do nothing.
