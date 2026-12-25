# Hints

## Hint 1

Without further settings, a Service of type `LoadBalancer` gets an address that AKS
creates and also deletes. Who has to own the address if it must outlive the Service?
Create that first, and mind its SKU and allocation method.

## Hint 2

A Service points to an existing address with annotations: one for the resource group
and one for the name. If the address stays `<pending>`, read the events with
`kubectl -n akslab-app describe service`. The cluster manages load balancers with its own
identity. Is that identity allowed to use something in *this* resource group?

## Hint 3

The identity in question is that of the control plane (`az aks show --query identity`),
not that of the nodes. It needs to manage network resources in the resource group that
holds the address. The restriction to the partner is a field in the specification of
the Service: `kubectl explain service.spec` lists it.
