# Solution: Ready for Black Friday

## Idea

| Wish | Setting |
|---|---|
| Two when quiet, never more than six | `minReplicas` and `maxReplicas` |
| Follows how busy it is | target of 60% average CPU utilization |
| Not too quick with switching off | `behavior.scaleDown.stabilizationWindowSeconds: 600` |

## Steps

```bash
kubectl apply -f - <<'EOF'
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: webshop
  namespace: akslab-app
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: webshop
  minReplicas: 2
  maxReplicas: 6
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: 60
  behavior:
    scaleDown:
      stabilizationWindowSeconds: 600
EOF

kubectl -n akslab-app get hpa webshop --watch
```

With this window the autoscaler uses the highest number of replicas that it wanted in the
last ten minutes. A short pause therefore changes nothing. Scaling up has no such window by
default, so new replicas come at once.

## Expected state

- One autoscaler with the limits 2 and 6, a target of 60%, and a window of 10 minutes.
- Its condition `ScalingActive` is `True`.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Six replicas all day | Costs three times as much on every other day |
| Without `behavior` | The default window is 5 minutes, shorter than the pause of last year |
| A window for scaling up as well | New replicas come too late, which was the complaint |

Tell the customer that this adds Pods, not nodes. Six of these fit on the present node. For
a larger shop you would also switch on the cluster autoscaler, and test with real load
before Friday.
