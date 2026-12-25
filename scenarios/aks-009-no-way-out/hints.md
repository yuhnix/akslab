# Hints

## Hint 1

Read the readiness message and look up the curl exit code. The name resolves, so DNS
is not the problem. Something accepts or drops the connection on the way.

## Hint 2

Follow the packet. What is the default route in the route table of the node subnet, and
which device is at that address? Then compare `az aks show --query networkProfile.outboundType`
with what you know of other clusters.

## Hint 3

List what the firewall policy allows (`az network firewall policy rule-collection-group list`).
One rule explains why images and the API server do work. Traffic that no rule allows is
refused. Which type of rule can match a host name in HTTPS traffic?
