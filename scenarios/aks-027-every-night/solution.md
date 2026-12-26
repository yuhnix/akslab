# Solution: Every Night at Two

## Idea

| Wish | Setting |
|---|---|
| Every night at two | a `CronJob` with schedule `0 2 * * *` |
| Our time, summer and winter | `timeZone: Europe/Amsterdam` |
| Never two at once | `concurrencyPolicy: Forbid` |
| Allowed in this namespace | the settings of the `restricted` Pod Security Standard |

## Steps

```bash
kubectl apply -f - <<'EOF'
apiVersion: batch/v1
kind: CronJob
metadata:
  name: nightly-overview
  namespace: akslab-app
spec:
  schedule: "0 2 * * *"
  timeZone: Europe/Amsterdam
  concurrencyPolicy: Forbid
  jobTemplate:
    spec:
      backoffLimit: 3
      template:
        spec:
          restartPolicy: Never
          automountServiceAccountToken: false
          securityContext:
            runAsNonRoot: true
            runAsUser: 1654
            seccompProfile:
              type: RuntimeDefault
          containers:
            - name: call
              image: mcr.microsoft.com/azurelinux/base/core:3.0
              command: [curl, --fail, --silent, --show-error, --max-time, "60", "http://bookings/healthz"]
              resources:
                requests:
                  cpu: 10m
                  memory: 16Mi
                limits:
                  memory: 64Mi
              securityContext:
                allowPrivilegeEscalation: false
                readOnlyRootFilesystem: true
                capabilities:
                  drop: [ALL]
EOF

kubectl -n akslab-app create job nightly-overview-test --from=cronjob/nightly-overview
kubectl -n akslab-app wait --for=condition=complete job/nightly-overview-test --timeout=2m
```

## Expected state

- The CronJob exists with the right schedule, time zone and policy.
- One job that was made from it has succeeded.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Schedule `0 1 * * *` in UTC | One hour wrong for half of the year |
| `concurrencyPolicy: Replace` | Stops the run that is still busy |
| A timer inside the application | With two replicas it runs twice |
| A script on somebody's laptop | Is what the hotel wants to get rid of |

Tell the customer what happens in the night that the clock goes forward: there is no two
o'clock then, so agree on what they expect. And ask who should get a message when a run
fails, because a CronJob does not send one.
