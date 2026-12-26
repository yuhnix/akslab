# What you built here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Part | Purpose |
|---|---|
| Azure Monitor workspace | Stores the numbers |
| Metrics add-on in AKS | Collects them, from the cluster and from your applications |
| PodMonitor | Says which application to visit |
| Azure Managed Grafana | Shows them, to people with a role |
| Prometheus rule group | Watches, day and night |

## Good to know

- Without its own Grafana this also works: the Azure portal has *Dashboards with Grafana* under Azure
  Monitor, free of charge. A managed Grafana is worth it for alerts, reports and other sources.
- You pay per measurement. Labels multiply: a number per customer becomes thousands of numbers.
- Numbers tell *that* something is wrong. For *why* you need logs and traces, with Container
  insights and OpenTelemetry.
- AKS-020 and AKS-029 use numbers to scale by themselves.
