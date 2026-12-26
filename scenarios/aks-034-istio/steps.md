# Steps

## Switch on the mesh

In a **service mesh** every Pod gets a small helper next to it, a *proxy*, and all traffic goes
through these helpers. They can encrypt, count, divide and refuse, while the application
notices nothing. **Istio** is the best-known mesh. Its control plane, *istiod*, tells all
proxies what to do.

AKS offers Istio as an add-on: Azure installs it, tests the combination with your Kubernetes
version, and supports it. You choose when to move to a new *revision*. The add-on itself is
free, but the proxies and istiod use part of your nodes.

This takes about five minutes.

**Done when** the add-on is enabled.

### Commands

```bash
az aks mesh enable -g "$RESOURCE_GROUP" -n "$CLUSTER"
```

```bash
kubectl -n aks-istio-system get pods
```

## Bring the applications in

The mesh runs, but your applications do not take part yet. A Pod gets its proxy at birth, and
only when its namespace has a label with the installed revision. The label that many Istio
examples use, `istio-injection=enabled`, does not work with the add-on.

So: set the label, and restart the applications. Afterwards every Pod shows `2/2` under `READY`:
the application and the proxy.

**Done when** every Pod in `akslab-app` has a proxy and is ready.

### Commands

```bash
REVISION=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query 'serviceMeshProfile.istio.revisions[0]' -o tsv)
kubectl label namespace akslab-app istio.io/rev="$REVISION" --overwrite
kubectl -n akslab-app rollout restart deployment
kubectl -n akslab-app get pods --watch      # stop with Ctrl-C when all are 2/2
```

## Encrypt everything

Between two proxies traffic is already encrypted, with certificates that istiod renews by itself.
Both sides show a certificate. That is **mutual TLS**, and it means that each side knows who the
other is.

But the proxies still accept unencrypted requests too, so that you can move applications into
the mesh one at a time. Try it: a Pod outside the mesh gets an answer. With mode `STRICT` that
ends.

**Done when** the namespace accepts only encrypted connections. Try the Pod outside the mesh
again: the connection is closed.

### Commands

Ask for a price from outside the mesh, before and after:

```bash
kubectl -n default run outsider --rm -i --restart=Never --image=mcr.microsoft.com/azurelinux/base/core:3.0 -- \
  curl -s -m 5 http://prices.akslab-app:8080/price
```

```bash
kubectl apply -f - <<'EOF'
apiVersion: security.istio.io/v1
kind: PeerAuthentication
metadata:
  name: default
  namespace: akslab-app
spec:
  mtls:
    mode: STRICT
EOF
```

## Send one in ten to version two

Service `prices` leads to both versions, so now half of the customers get the new one. The log of
the web shop shows it. Kubernetes can only spread evenly over Pods: for ten percent you would
need nine old Pods for each new one.

The mesh decides per request. A **DestinationRule** divides the Pods into *subsets* by their
labels. A **VirtualService** says which share goes where. This is called a *canary release*. If
version two disappoints, you set its weight to 0 and it is over within seconds.

**Done when** version two gets 10% and version one the rest.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: networking.istio.io/v1
kind: DestinationRule
metadata:
  name: prices
  namespace: akslab-app
spec:
  host: prices
  subsets:
    - name: v1
      labels:
        version: v1
    - name: v2
      labels:
        version: v2
---
apiVersion: networking.istio.io/v1
kind: VirtualService
metadata:
  name: prices
  namespace: akslab-app
spec:
  hosts: [prices]
  http:
    - route:
        - destination:
            host: prices
            subset: v1
          weight: 90
        - destination:
            host: prices
            subset: v2
          weight: 10
EOF
```

```bash
kubectl -n akslab-app logs deployment/webshop -c app --tail 100 | grep -c '"v2"' 
```

## Let only the web shop in

The visitor asks for prices as well, and gets them. Because of mutual TLS every caller shows
who it is: its **service account**. You can therefore make a rule about *who*, instead of about
addresses that change all the time.

As soon as one policy with action `ALLOW` applies to a Pod, everything that it does not mention
is refused, with status 403.

The name in the rule is that of the service account of the web shop: the domain of the mesh,
the namespace, and the account.

**Done when** only the web shop may call the price service. Look in both logs: the web shop
keeps getting prices, the visitor gets 403.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: security.istio.io/v1
kind: AuthorizationPolicy
metadata:
  name: prices
  namespace: akslab-app
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: prices
  action: ALLOW
  rules:
    - from:
        - source:
            principals: [cluster.local/ns/akslab-app/sa/webshop]
EOF
```

```bash
kubectl -n akslab-app logs deployment/webshop -c app --tail 3
kubectl -n akslab-app logs deployment/visitor -c app --tail 3
```
