# Solution: Restarted Too Soon

## Root cause

The liveness probe starts after 5 seconds, checks every 5 seconds and gives up after 3
failures. The planner therefore gets about 20 seconds. The map needs 60. Kubernetes
restarts the container, and loading begins again.

## Repair

A startup probe gives the planner time to start. Until it passes, the liveness probe does
not run. Afterwards the liveness probe is as strict as before.

```bash
kubectl -n akslab-app patch deployment route-planner --type json -p '[{
  "op": "add",
  "path": "/spec/template/spec/containers/0/startupProbe",
  "value": {
    "exec": {"command": ["/bin/sh", "-c", "test -s /run/app/alive"]},
    "periodSeconds": 5,
    "failureThreshold": 36
  }
}]'
```

The planner now gets up to three minutes to start.

## Expected state

- `route-planner` is Ready after about a minute, without restarts.
- The liveness probe is unchanged: a planner that hangs is restarted within a minute.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Remove the liveness probe | A planner that hangs stays that way, as last year |
| `failureThreshold: 20` on the liveness probe | A hang is noticed more than a minute later |
| `initialDelaySeconds: 90` | Works, but every restart waits 90 seconds, and it fails again with a larger map |
| More CPU | The map does not load faster |
