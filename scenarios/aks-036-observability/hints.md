# Hints

## Hint 1

No dashboards or numbers in Grafana yet? The first numbers take five to ten minutes.
`kubectl -n kube-system get pods | grep ama-metrics` shows whether the collector runs.

## Hint 2

`Forbidden` in Grafana means that a role has not arrived yet. Sign out and in again after a
few minutes. You need *Grafana Admin* on Grafana, and Grafana needs *Monitoring Data Reader*
on the workspace.

## Hint 3

The cluster is visible but the orders are not? Compare the labels in the monitor with
`kubectl -n akslab-app get pods --show-labels`. The port must be the *name* `metrics`, not a
number.
