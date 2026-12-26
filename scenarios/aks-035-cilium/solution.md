# What you built here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Policy | What it arranged |
|---|---|
| `default-deny` | Nothing goes in or out |
| `stock-read-only` | The web shop comes in, only for `GET /stock` |
| `webshop-to-stock` | The way out of the web shop to the stock |
| `webshop-to-supplier` | DNS, and one name on the internet |

## Good to know

- Rules about HTTP pass through an extra program on the node. That takes some time per request,
  and it cannot look inside HTTPS. Use them where they matter.
- Rules about names are only as good as the name. Anybody can put something on a shared
  domain such as that of a large cloud storage service.
- To see refused traffic, Advanced Container Networking Services also includes **Hubble**. It shows
  live who talks to whom and what is dropped. `kubectl -n kube-system get pods -l k8s-app=hubble-relay`
  shows whether it runs.
- AKS-019 practises an incident with ordinary network policies.
