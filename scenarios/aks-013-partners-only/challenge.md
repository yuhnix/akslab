# Request: open the price feed to a partner

**From:** the pricing team | **Approximate duration:** 45 minutes

> Good morning! Our price feed has been running inside the cluster for a while, without
> any trouble. From next month a partner wants to read it over the internet. They enter
> our address in their firewall by hand, and a change takes them three weeks, so the
> address really must stay the same, even if we ever set up the service again. Other
> companies should not be able to see our prices. The partner's network is
> 203.0.113.0/24.

Nothing is broken. The network architect added a few agreements.

## Requirements

- The feed is reachable on port 80 of a public IPv4 address, through a Kubernetes Service
  of type `LoadBalancer` in namespace `akslab-app`. No ingress controller for this
  one feed. Encryption follows later, together with the partner.
- The address is a resource of its own in the resource group of the cluster
  (`$RESOURCE_GROUP`), not in the node resource group that AKS manages. It stays when
  the Service is deleted.
- Only 203.0.113.0/24 has access. You may add single addresses (`/32`), such as your
  own, to test.
- The application stays unchanged and Ready. Colleagues inside the cluster keep using
  the name `price-feed`.

## Done when

- A load balancer leads port 80 of the fixed address to Deployment `price-feed`.
- Everyone except the partner, and any address you test from, is kept out.

`akslab check` judges the configuration and sends no traffic from outside. To see the
feed yourself, add your own address and open it in a browser. The partner's network
is an example range that nobody on the internet has.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
