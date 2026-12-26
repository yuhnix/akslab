# Hints

## Hint 1

The address is right and nobody answers, not even with a refusal. Something on the way
throws the traffic away. List what Azure has on the path between the two subnets.

## Hint 2

Look at the rules around the data subnet: `az network nsg rule list -g "$RESOURCE_GROUP"
--nsg-name "$SECURITY_GROUP" -o table`. Azure reads them in the order of their priority
and stops at the first match. Which one matches the traffic from the cluster?

## Hint 3

With which address does a Pod arrive at a machine outside the cluster? This cluster uses
Azure CNI Overlay: Pods have addresses that the network does not know. Look at the range
of the subnet that the nodes are in, and at the range in the rule.
