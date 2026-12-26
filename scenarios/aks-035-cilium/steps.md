# Steps

## Switch on the extra rules

This cluster uses **Cilium** for its network. Cilium runs small programs inside the Linux kernel of
every node, with a technique called eBPF. These see every packet, know which Pod sent it, and
decide at once.

Every cluster with Cilium can enforce ordinary network policies, about Pods and ports. For
rules about *names* on the internet and about *HTTP* you need **Advanced Container Networking
Services**. It costs a few cents per node per hour, which is included in the estimate.

First see how open everything is: `curious` reads the stock without any trouble.

Enabling it takes about five minutes. The network programs restart on every node.

**Done when** the service is on, with policies of level L7.

### Commands

```bash
kubectl -n akslab-app exec deployment/curious -- python3 -c \
  "import urllib.request as r; print(r.urlopen('http://stock:8080/stock', timeout=3).read())"
```

```bash
az aks update -g "$RESOURCE_GROUP" -n "$CLUSTER" --enable-acns --acns-advanced-networkpolicies L7
```

## Close every door

Start with everything closed, and open only what is needed. The other way round you always
forget something.

This policy applies to every Pod, because `podSelector` is empty. It names both directions and
allows nothing in either. Traffic out matters as well: a burglar wants to take something
along, and usually fetches tools from the internet first.

The web shop stops working now. That is right: it is `0/1` until step four is done. Try the
command of `curious` again; it gets no answer either.

**Done when** nothing goes in or out by default.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: default-deny
  namespace: akslab-app
spec:
  podSelector: {}
  policyTypes: [Ingress, Egress]
EOF
```

## Let the shop only read

Traffic between two Pods passes two doors: out of the first, into the second. Both must open.

An ordinary network policy could say: the web shop may reach the stock on port 8080. But then
it can still delete everything, because `DELETE` uses the same port. A **CiliumNetworkPolicy** can
look inside the request. The first policy lets the web shop in at `stock`, only for `GET /stock`.
Any other request gets status 403.

The second policy opens the door out of the web shop, towards `stock`.

**Done when** the web shop, and nobody else, may do `GET /stock` and nothing more.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: stock-read-only
  namespace: akslab-app
spec:
  endpointSelector:
    matchLabels:
      app.kubernetes.io/name: stock
  ingress:
    - fromEndpoints:
        - matchLabels:
            app.kubernetes.io/name: webshop
      toPorts:
        - ports:
            - port: "8080"
              protocol: TCP
          rules:
            http:
              - method: GET
                path: /stock
---
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: webshop-to-stock
  namespace: akslab-app
spec:
  endpointSelector:
    matchLabels:
      app.kubernetes.io/name: webshop
  egress:
    - toEndpoints:
        - matchLabels:
            app.kubernetes.io/name: stock
      toPorts:
        - ports:
            - port: "8080"
              protocol: TCP
EOF
```

## Open one address outside

The supplier is a name, not an address. The addresses behind it change whenever they like, so a
rule with addresses would break one day.

Cilium solves that by following the DNS questions of the Pod. The first rule allows questions to
the DNS service of the cluster, and lets Cilium read the answers. The second allows
connections to the addresses that belonged to this name, on the port for HTTPS. Without the
first rule the second does nothing, because Cilium then knows no addresses.

**Done when** the web shop may reach only this name, on port 443.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: webshop-to-supplier
  namespace: akslab-app
spec:
  endpointSelector:
    matchLabels:
      app.kubernetes.io/name: webshop
  egress:
    - toEndpoints:
        - matchLabels:
            k8s:io.kubernetes.pod.namespace: kube-system
            k8s:k8s-app: kube-dns
      toPorts:
        - ports:
            - port: "53"
              protocol: ANY
          rules:
            dns:
              - matchPattern: "*"
    - toFQDNs:
        - matchName: mcr.microsoft.com
      toPorts:
        - ports:
            - port: "443"
              protocol: TCP
EOF
```

## See the shop work again

The web shop is ready again when it can read the stock and reach the supplier. Now try what
should not work: from inside the web shop, delete the stock and visit another website. The first
gives 403, because Cilium answers instead of the stock service. The second gets no answer.

So even somebody who breaks into the web shop can do very little.

**Done when** the web shop is ready again.

### Commands

```bash
kubectl -n akslab-app get pods
kubectl -n akslab-app logs deployment/webshop --tail 3
```

```bash
kubectl -n akslab-app exec deployment/webshop -- python3 -c \
  "import urllib.request as r; r.urlopen(r.Request('http://stock:8080/stock', method='DELETE'), timeout=3)" 2>&1 | tail -1
```

```bash
kubectl -n akslab-app exec deployment/webshop -- python3 -c \
  "import urllib.request as r; r.urlopen('https://www.example.com', timeout=3)" 2>&1 | tail -1
```
