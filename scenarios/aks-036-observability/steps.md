# Steps

## Make a place for the numbers

**Prometheus** is the standard for numbers in Kubernetes. It visits every application regularly,
reads a page with numbers, and stores them with the time. Running it yourself means storage,
updates and backups. **Azure Monitor managed service for Prometheus** does that for you. You pay for the
number of measurements.

The measurements go into an **Azure Monitor workspace**. Make it yourself, in the resource group
of the lab. If you leave that to Azure, it makes one in another group, which then stays behind.

**Done when** the workspace exists.

### Commands

```bash
az monitor account create -g "$RESOURCE_GROUP" -n "amw-${CLUSTER: -10}" -l "$LOCATION"
```

## Make a Grafana

**Grafana** draws the numbers. **Azure Managed Grafana** is a Grafana that Azure runs, where you sign in with
your own Entra ID account.

The creation command normally also lets Grafana read all monitoring data in your whole
subscription. That is more than this customer needs, and that permission would stay behind
after the lab. So skip it, and give two permissions yourself: you may manage this Grafana, and
in the next step Grafana may read this one workspace.

This takes about five minutes. Grafana costs money per hour and per person who signs in that
month. Both are in the estimate.

**Done when** Grafana is ready. The check shows its address.

### Commands

```bash
az extension add --upgrade --name amg
az grafana create -g "$RESOURCE_GROUP" -n "amg-${CLUSTER: -10}" -l "$LOCATION" --skip-role-assignments true
```

```bash
GRAFANA_ID=$(az grafana show -g "$RESOURCE_GROUP" -n "amg-${CLUSTER: -10}" --query id -o tsv)
az role assignment create --role "Grafana Admin" --scope "$GRAFANA_ID" \
  --assignee-object-id "$(az ad signed-in-user show --query id -o tsv)" --assignee-principal-type User
```

## Connect the cluster

Now the parts come together. This command installs a collector on the nodes, tells it which
workspace to use, and links Grafana to that workspace. Azure also adds ready-made dashboards
for Kubernetes.

The last command lets Grafana read the workspace, and only this one.

It takes about five minutes, and then a few more before the first numbers arrive. Open Grafana,
go to *Dashboards*, *Azure Managed Prometheus*, and choose *Kubernetes / Compute Resources / Cluster*.

**Done when** the metrics of the cluster go to your workspace, and Grafana is linked to it.

### Commands

```bash
WORKSPACE_ID=$(az monitor account show -g "$RESOURCE_GROUP" -n "amw-${CLUSTER: -10}" --query id -o tsv)
GRAFANA_ID=$(az grafana show -g "$RESOURCE_GROUP" -n "amg-${CLUSTER: -10}" --query id -o tsv)
az aks update -g "$RESOURCE_GROUP" -n "$CLUSTER" --enable-azure-monitor-metrics \
  --azure-monitor-workspace-resource-id "$WORKSPACE_ID" --grafana-resource-id "$GRAFANA_ID"
```

```bash
az role assignment create --role "Monitoring Data Reader" --scope "$WORKSPACE_ID" \
  --assignee-object-id "$(az grafana show -g "$RESOURCE_GROUP" -n "amg-${CLUSTER: -10}" --query identity.principalId -o tsv)" \
  --assignee-principal-type ServicePrincipal
```

```bash
kubectl -n kube-system get pods | grep ama-metrics
```

## Measure the orders

Everything so far is about the cluster: CPU, memory, Pods. That a node is healthy says nothing
about orders that fail. The most valuable numbers come from the application itself.

First look at the page that the application offers. Then make a **PodMonitor**, which tells the
collector which Pods to visit, on which port. Note the group `azmonitoring.coreos.com`: the managed
service uses its own, so that it does not get in the way of a Prometheus you run yourself.

After a few minutes you can ask questions in Grafana, under *Explore*. A counter only goes up, so
you ask how fast: `sum(rate(shop_orders_total[5m]))` is the number of orders per second.

**Done when** a monitor selects the Pods of `orders` and their port `metrics`.

### Commands

```bash
kubectl -n akslab-app exec deployment/orders -- python3 -c \
  "import urllib.request as r; print(r.urlopen('http://localhost:8080/metrics').read().decode())"
```

```bash
kubectl apply -f - <<'EOF'
apiVersion: azmonitoring.coreos.com/v1
kind: PodMonitor
metadata:
  name: orders
  namespace: akslab-app
spec:
  labelLimit: 63
  labelNameLengthLimit: 511
  labelValueLengthLimit: 1023
  selector:
    matchLabels:
      app.kubernetes.io/name: orders
  podMetricsEndpoints:
    - port: metrics
EOF
```

## Raise the alarm

Nobody looks at a dashboard all day. An **alert rule** does: Azure evaluates a question every
minute, and raises an alert when the answer stays wrong for some time.

A good alert is about what the customer notices, not about a busy processor. This one says: more
than 5% of the orders failed, for five minutes. A *share* works on quiet and busy days alike.

In this lab one in ten fails, so the alert really goes off after a while. Look in the Azure
portal under *Monitor*, *Alerts*. To get a message, you would connect an *action group* with an
e-mail address or telephone number.

**Done when** a rule watches the failed orders.

### Commands

```bash
az extension add --upgrade --name alertsmanagement --allow-preview true
WORKSPACE_ID=$(az monitor account show -g "$RESOURCE_GROUP" -n "amw-${CLUSTER: -10}" --query id -o tsv)
az alerts-management prometheus-rule-group create -g "$RESOURCE_GROUP" -n orders -l "$LOCATION" \
  --enabled true --interval PT1M --scopes "$WORKSPACE_ID" --rules '[{
    "alert": "OrdersFail",
    "expression": "sum(rate(shop_order_errors_total[5m])) / sum(rate(shop_orders_total[5m])) > 0.05",
    "for": "PT5M", "severity": 2, "enabled": true,
    "annotations": {"summary": "More than 5% of the orders fail"}}]' 
```
