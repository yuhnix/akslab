# Solution: Month-End Crash

## Root cause

The container may use 64 MiB of memory. The figures of this month need about 90 MiB. At
the moment the container passes its limit, the Linux kernel ends it. Kubernetes shows
this as `Reason: OOMKilled`, exit code 137 (128 + signal 9). The application gets no
chance to write anything, so its log looks innocent.

## Repair

```bash
kubectl -n akslab-app set resources deployment/month-report \
  --requests=memory=128Mi --limits=memory=256Mi
```

The limit leaves room for a busier month. The request tells the scheduler what the
application really uses, so that the node is not promised twice.

## Expected state

- `month-report` is Ready and its restart count stays the same.
- It still has a memory limit.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Remove the limit | One bad month can take the memory of every neighbour on the node |
| A limit of several GiB | Hides a memory leak until the node itself is full |
| A larger node | The limit belongs to the container; it would still be ended at 64 MiB |
| More replicas | Every replica loads all figures and is ended in the same way |

In production, first look at the use over time with
`kubectl top pod` or Container insights. A line that never stops rising is a leak, and
then a higher limit only buys time.
