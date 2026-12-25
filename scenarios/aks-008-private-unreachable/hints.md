# Hints

## Hint 1

Take the path apart: name, address, connection. Get the API server's name with
`az aks show --query privateFqdn` and look it up on the VM with `getent hosts` or
`resolvectl query`. Which of the three steps fails?

## Hint 2

A peering connects addresses, not names. The name of a private API server exists only
in a private DNS zone. Find out where AKS keeps that zone; it is not in the resource
group of the cluster itself.

## Hint 3

A private DNS zone answers only in virtual networks that are linked to it. List the
links of the zone in the node resource group with
`az network private-dns link vnet list`. Which network is missing?
