# Solution: The Missing Replica

## Root cause

The namespace has a `ResourceQuota` named `team-budget` that allows requests for 600m CPU
in total. Every replica requests 250m. Two replicas use 500m, and the third one would make
it 750m. The API server refuses that Pod, so it never exists. The refusal is an event on
the ReplicaSet and a condition on the Deployment:

```bash
kubectl -n akslab-app describe replicaset
# Error creating: pods "tickets-..." is forbidden: exceeded quota: team-budget
```

## Repair

A replica claims five times what it uses. With 200m each, three replicas fit exactly, and
200m is also what the busiest moment needed.

```bash
kubectl -n akslab-app set resources deployment/tickets --requests=cpu=200m
```

## Expected state

- Three Ready replicas.
- `kubectl -n akslab-app describe resourcequota team-budget` shows 600m of 600m CPU, or
  less when you chose a lower request.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Raise or delete the quota | It is an agreement between teams, not a technical detail |
| Accept two replicas | The customer asked for three |
| Remove the CPU request | The quota covers CPU, so then every Pod is refused |
| Add a node | The quota does not look at nodes at all |

When a request cannot be lowered, the honest answer is to ask the platform team for a
larger budget, with measurements.
