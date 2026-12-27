# Cost and safety

## What a session costs

`akslab estimate aks-001 --ttl 2h` reads current retail prices and lists each
component. On 25 December 2026 it gave about EUR 2.05 for West Europe, including 21%
tax and one hour of cleanup margin. Two D4as v5 nodes are nearly all of it. The
[scenario list](../README.md#workflow) shows the others.

Some scenarios let you add nodes. The estimate assumes that they run for the whole
session, in the 2-vCPU size that `akslab context` shows as `SMALL_NODE_SIZE`. Larger
or more nodes than the scenario asks for are not in it.

In the tutorial AKS-014 you create everything yourself. The estimate is for what the steps
ask, during the whole session; anything larger or extra is not in it. Create nothing
outside `$RESOURCE_GROUP`, because AKSLab does not remove that.

The advanced tutorials deploy a cluster, and you add services to it. The estimate includes
those with a fixed price. Text for the models of AKS-038 and AKS-040 costs a few cents and is
not in it.
In AKS-036 EUR 6.60 of the estimate is the fee for one Grafana user, which counts per month
and not per hour. Doing the lab twice in a month may count twice.

The estimate is not a quote. It leaves out your discounts, credits and exchange
rate, traffic above the stated assumptions, and paid plans that your subscription
applies by itself, such as Microsoft Defender for Containers (`doctor` warns about
that one). A mandatory component without a price blocks the launch.

The expiry service costs a small amount every month; `bootstrap` shows it.

## Limits

| Setting | Default | |
|---|---|---|
| `maxActiveSessions` | 1 | fixed in this release |
| `defaultTtlMinutes` / `maxTtlMinutes` | 120 / 240 | cannot be extended while running |
| `maxEstimatedSessionCostEur` | 5 | above it, `--accept-cost` is needed, as for AKS-036 |
| `plannedMonthlyBudgetEur` | 25 | compared with the estimates of this month's sessions |
| `requireCloudJanitor` | true | cannot be switched off |
| `allowExpensiveProfiles` | false | set to `true` in `config.yaml` for AKS-009 and AKS-010 |

Azure Firewall Basic costs about EUR 0.40 per hour with its two addresses, also when
it is idle. Those two scenarios therefore need that explicit setting, and their
estimate includes a longer cleanup margin.

An Azure budget only sends messages. It does not stop spending, and cost data is
often a day behind.

## How a lab ends

1. `akslab destroy`, or
2. the janitor, within about an hour after expiry, with your computer off, or
3. `akslab cleanup`, from any computer with the same configuration and sign-in.

A key vault (AKS-004, AKS-031) remains in Azure's list of deleted vaults, at no cost. `destroy`
and `cleanup` purge it. After removal by the janitor it stays there for seven days.

The Azure OpenAI resource of AKS-038 or AKS-040 also stays in a list of deleted resources, for 48 hours
and at no cost. Until then it may keep its quota. To free that at once:
`az cognitiveservices account list-deleted`, and then `az cognitiveservices account purge`.

The workspace of AKS-036 has a resource group of its own, `MA_<workspace>_<region>_managed`.
Azure made it and removes it together with the workspace.

All three use the registry in your subscription and check ownership before they
delete. On a mismatch they delete nothing and report a conflict. While any session
is unresolved, a new one cannot start.

The gap that remains: if Azure Automation itself is unavailable after a launch,
nothing removes the lab until it returns. `start` checks the heartbeat, but cannot
see the future. Look at `akslab status` when you are done.

## Emergency manual cleanup

Use this when AKSLab cannot run or `destroy` and `cleanup` keep failing.
**Do not delete groups by name pattern.** Handle one session at a time.

1. List what AKSLab owns:

   ```bash
   az group list --subscription "$SUBSCRIPTION_ID" --tag akslab-managed=true \
     --query "[].{name:name, session:tags.\"akslab-session\", state:properties.provisioningState}" -o table
   ```

2. Pick one session group (`rg-akslab-<session>`). Check that the session tag equals
   the last part of the name and look at the content:

   ```bash
   RG=rg-akslab-xxxxxxxxxx
   az group show --subscription "$SUBSCRIPTION_ID" -n "$RG" --query tags
   az resource list --subscription "$SUBSCRIPTION_ID" -g "$RG" -o table
   ```

   Stop if you see anything that is not part of the scenario: a cluster, a registry or
   vault, identities, networks, a firewall or a VM.

3. Delete that group. AKS then removes `<name>-nodes`:

   ```bash
   az group delete --subscription "$SUBSCRIPTION_ID" -n "$RG"
   az group exists --subscription "$SUBSCRIPTION_ID" -n "$RG"
   az group exists --subscription "$SUBSCRIPTION_ID" -n "$RG-nodes"
   ```

   Both must print `false`. If the node group stays, first check with
   `az group show -n "$RG-nodes" --query managedBy` that it belonged to a cluster in
   `$RG`, and then delete it the same way.

4. Leave `rg-akslab-control` in place: it is the expiry service. The next sweep marks
   the session as destroyed.

If Azure refuses the deletion, look for a lock (`az lock list -g "$RG"`), a policy or
a missing role. Stopping the cluster (`az aks stop`) lowers the cost meanwhile, but
disks, the load balancer and the registry continue to bill.
