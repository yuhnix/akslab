# Solution: The Forecast Nobody Trusts

## Root cause

Since Monday the predictor uses model `v3`. Its card looks better than that of `v2`: an
error of 3.8 against 4.0 percent. But the two numbers come from different exams.

| Model | Made from | Exam | Error |
|---|---|---|---|
| `v1` | every third week of 2024 | 33 days, all seasons | 7.2 |
| `v2` | a whole year | 33 days, all seasons | 4.0 |
| `v3` | **December to February** | **the last 14 days of the same winter** | 3.8 |

`v3` has never seen a warm day, and its exam did not ask about one. This week it is 27 to 31
degrees. Above 18 degrees people buy much more ice cream, and `v3` does not know that. The
numbers say so: its third weight, for the degrees above 18, is `0.0`.

Nothing in Kubernetes is broken, so no Pod, log or metric of the platform shows it.

## Repair

Go back to `v2`. The setting comes from a ConfigMap, and Pods read it only when they start:

```bash
kubectl -n akslab-app patch configmap predictor-settings --type merge -p '{"data":{"MODEL_VERSION":"v2"}}'
kubectl -n akslab-app rollout restart deployment/predictor
kubectl -n akslab-app rollout status deployment/predictor --timeout=120s
```

## Expected state

- The predictor uses `v2`, and the forecast of this week is 8% off.
- `forecast-check` is Ready.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Raise the limit of `forecast-check` | Switches off the only alarm that worked |
| Go back to `v1` | Better than `v3`, but 16% off this week |
| Change the weights of `v3` by hand | Nobody can explain or repeat that model |
| More replicas or a larger node | The wrong answer comes faster |

## How to prevent it

- Give every model the *same* exam, and let it cover every season. AKS-039 builds such a
  gate.
- Let a new model run along first, without using its answers, and compare. This is called a
  *shadow deployment*.
- Keep comparing with reality. Without `forecast-check` the parlours would have been the
  alarm.
