# Solution: The Lost Database Name

## Root cause

AKS lets you extend CoreDNS with the ConfigMap `coredns-custom` in `kube-system`. The entry
`data-team.server` in it sends every question about `data.akslab.internal` to
`10.20.9.4`, the DNS server that was switched off. The questions get no answer.

Without that entry CoreDNS sends the question to the DNS of the node, which is Azure DNS,
and Azure DNS knows the private zone because it is linked to this network.

## Repair

Remove only the entry of the data team, and restart CoreDNS:

```bash
kubectl -n kube-system patch configmap coredns-custom --type json \
  -p '[{"op":"remove","path":"/data/data-team.server"}]'

kubectl -n kube-system rollout restart deployment/coredns
kubectl -n kube-system rollout status deployment/coredns
```

The restart replaces the Pods one by one, so the DNS service stays available.

## Expected state

- `customers.data.akslab.internal` gives `10.20.8.10` inside the cluster.
- The entry `partner.server` is still there.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Delete the whole ConfigMap | Breaks the names of the other team |
| `hostAliases` in the Deployment | A fixed address that is wrong after the next move |
| Forward the zone to `168.63.129.16` | Works, but it is a setting that does what already happens without it |
| Edit the ConfigMap `coredns` | AKS manages it and overwrites your change |

Before you switch off a DNS server, look at who still asks it something. The query log of
the server would have shown the addresses of the cluster's nodes.
