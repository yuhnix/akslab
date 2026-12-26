# What you built here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Object | What it arranged |
|---|---|
| Label `istio.io/rev` | New Pods get a proxy of this revision |
| PeerAuthentication | Only encrypted connections with a known sender |
| DestinationRule, VirtualService | Nine in ten to version one, one in ten to version two |
| AuthorizationPolicy | Only the service account of the web shop may call |

## Do you need a mesh?

A mesh costs memory and CPU per Pod, and it is one more thing to understand during an incident.
For encryption between nodes or rules about who may talk to whom, Cilium can be enough: see
AKS-035. A mesh pays off with many services, canary releases and strict demands on identity.

## What a real environment still needs

- **A way in**: an ingress gateway, with a certificate for the outside.
- **More room**: istiod runs twice and asks for memory. One node is only enough for practice.
- **Upgrades**: a new revision runs next to the old one, and you move one namespace at a time.
- **Insight**: the proxies count every request. Send that to Prometheus, as in AKS-036.
