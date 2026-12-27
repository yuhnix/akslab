# Solution: A Fresh Model Every Monday

## Idea

| Wish | Setting |
|---|---|
| Every Monday at three | a `CronJob` with schedule `0 3 * * 1` |
| Our time, summer and winter | `timeZone: Europe/Amsterdam` |
| Never two at once | `concurrencyPolicy: Forbid` |
| Only a better model | the option `--only-if-better` of `train.py` |
| In use without a restart | the same disk as `predictor` |

## Steps

```bash
kubectl apply -f - <<'EOF'
apiVersion: batch/v1
kind: CronJob
metadata:
  name: weekly-training
  namespace: akslab-app
spec:
  schedule: "0 3 * * 1"
  timeZone: Europe/Amsterdam
  concurrencyPolicy: Forbid
  jobTemplate:
    spec:
      backoffLimit: 1
      template:
        spec:
          automountServiceAccountToken: false
          restartPolicy: Never
          securityContext:
            runAsNonRoot: true
            runAsUser: 1000
            runAsGroup: 1000
            fsGroup: 1000
            seccompProfile:
              type: RuntimeDefault
          containers:
            - name: weekly-training
              image: mcr.microsoft.com/azurelinux/base/python@sha256:1c2474330800aa8e2d29a823d4efbf55100360284a5823dd5fd74a14c10d6c37
              command: [python3, -u, /code/train.py, --only-if-better]
              resources:
                requests:
                  cpu: 20m
                  memory: 48Mi
                limits:
                  cpu: 500m
                  memory: 192Mi
              securityContext:
                allowPrivilegeEscalation: false
                readOnlyRootFilesystem: true
                capabilities:
                  drop: [ALL]
              volumeMounts:
                - name: pipeline
                  mountPath: /code
                - name: history
                  mountPath: /history
                - name: models
                  mountPath: /models
          volumes:
            - name: pipeline
              configMap:
                name: pipeline
            - name: history
              configMap:
                name: history
            - name: models
              persistentVolumeClaim:
                claimName: models
EOF

kubectl -n akslab-app create job weekly-training-test --from=cronjob/weekly-training
kubectl -n akslab-app wait --for=condition=complete job/weekly-training-test --timeout=3m
kubectl -n akslab-app logs job/weekly-training-test
```

The log shows that the old model was 7.2% off and the new one 4.0%, so the new one is in
use. Start a second Job from the same figures and nothing changes, because an equal model is
not better.

`fsGroup: 1000` gives the Pod access to the disk. `predictor` uses the same group.

## Expected state

- The CronJob exists with the right schedule, time zone and policy.
- One Job that was made from it has succeeded, with the disk of the predictor.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Without `--only-if-better` | Every model comes into use, also one made from a broken file |
| A volume of its own | The training succeeds, and the predictor never sees the result |
| Schedule `0 2 * * 1` in UTC | One hour wrong for half of the year |
| Training inside `predictor` | Competes with the answers for processor time, and happens once per replica |

Tell the customer three things. The Job and the predictor share an Azure disk, which works
while both run on the same node; with more nodes, move the models to Azure Files. Old models
stay on the disk, so agree on how long to keep them. And the exam of the program uses a
fixed set of days: renew it now and then, or the models get good at an old exam.
