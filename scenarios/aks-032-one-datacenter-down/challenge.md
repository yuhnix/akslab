# Request: survive the loss of a datacenter

**From:** the director of the web shop | **Approximate duration:** 50 minutes

> I read that a datacenter in our region was down for hours last week. What happens to our
> shop in such a case? My colleague says we have two copies, but that they are on the same
> machine. I want to keep selling when one datacenter fails. It should stay like that, also
> after the next update. And when you do maintenance, one copy must always keep running.

Nothing is broken. You decide how to build it.

## Requirements

- The replicas of `webshop` run in at least two availability zones of the region.
- Kubernetes must enforce this. A replica that would break the rule waits instead.
- Planned maintenance never takes down the last replica, and is still possible.
- Use at most two extra nodes of the size that `akslab context` shows as
  `SMALL_NODE_SIZE`.
- The shop stays online while you work, and keeps its image and at least two replicas.

## Done when

- `webshop` in namespace `akslab-app` runs as described.

You do not have to switch off a datacenter. But do think through what happens when one
fails: which nodes are left, and which replicas?

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
