# Solution: The Autoscaler That Stands Still

## Root cause

The target is 70% CPU *utilization*. Kubernetes calculates that as the measured use
divided by the CPU **request** of the container. The container has a request for memory
and none for CPU, so there is nothing to divide by. The autoscaler reports this and does
nothing:

```text
ScalingActive  False  FailedGetResourceMetric
... missing request for cpu in container app of Pod tickets-...
```

## Repair

```bash
kubectl -n akslab-app set resources deployment/tickets --requests=cpu=100m
```

New Pods start. After one to five minutes the autoscaler has measurements:

```bash
kubectl -n akslab-app get hpa tickets --watch
```

Choose the request with care, because it now also decides when scaling starts. With 100m,
a third replica comes when the average is above 70m.

## Expected state

- `kubectl -n akslab-app get hpa` shows a percentage instead of `<unknown>`.
- Condition `ScalingActive` is `True`; the limits are still 2, 5 and 70%.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Five replicas by hand | Paid for all day, and the autoscaler would still not work |
| Install metrics-server | AKS already has it, and the measurements are there |
| Scale on memory instead | Memory of this application hardly changes with the number of visitors |

An autoscaler that cannot calculate keeps the current number of replicas and stays silent.
Set an alert on the condition `ScalingActive`.
