# Troubleshooting

Start with `akslab doctor`; it names the blocker and the remedy. `--verbose` shows
diagnostics with credentials removed.

| Symptom | Cause and remedy |
|---|---|
| `not signed in` or a token error | `az login --tenant <tenant>`. The account must see the enrolled subscription. |
| Token belongs to another tenant | The configuration names a different tenant than your sign-in. AKSLab stops on purpose. |
| `kubelogin` missing | `az aks install-cli`, and make sure its directory is on your `PATH`. |
| Permissions missing: `roleAssignments/write` | Contributor is not enough. Ask for Role Based Access Control Administrator as well. |
| Resource provider not registered | `az provider register -n <provider>` and wait a few minutes. AKS-004 and AKS-031 need `Microsoft.KeyVault`; the [advanced tutorials](getting-started.md#advanced-tutorials) need others. |
| `this scenario uses an expensive profile` | AKS-009 and AKS-010 contain a firewall. Read [the costs](cost-and-safety.md#limits) and set it to `true`. |
| `kubectl` cannot reach the cluster of AKS-008 | Intended: its API is private. Use the management VM, as the ticket shows. |
| `The deleted key vault ... could not be purged` | Harmless and free. Azure removes it after seven days. Purging needs a role on the subscription. |
| Not enough quota | Many new subscriptions have no Dasv5 quota but do have Dasv6: run `akslab init --force ... --vm-size Standard_D4as_v6`. Otherwise request vCPUs in the portal. AKSLab does not silently pick another VM size. |
| Expiry service: heartbeat too old | See the jobs of `aa-akslab-janitor` in `rg-akslab-control`. `akslab bootstrap` updates it and runs a new check. |
| Expiry service: other runbook version | You updated AKSLab. Run `akslab bootstrap` again. |
| Bootstrap waits long on the first run | New role assignments need several minutes to work. It retries by itself. |
| `another session is active` | `akslab status`. If it was started elsewhere: `akslab cleanup --session <id>`. |
| The page asks for the address in the terminal | Every `akslab web` has a new secret, and each tab needs it. Open the complete printed address. |
| `kubectl`: Forbidden right after start | Your cluster role is still propagating. Wait a few minutes. |
| AKS-014: a check does not see what you made | The name differs, or the variables are empty in a new terminal. Run `eval "$(akslab context --shell)"` again and compare names. |
| `kubectl`: connection timed out | Your IP address changed and is no longer in `authorizedIpRanges`. |
| The starting state could not be demonstrated | The environment does not show the intended problem. For AKS-001 and AKS-006 the usual cause is a broad role inherited from the subscription. AKSLab removes the session, because the exercise would be meaningless. |
| `check` still fails after a correct repair | Role assignments take minutes to propagate, and the kubelet backs off. Restart the rollout and check again. New nodes and private DNS links need a few minutes as well. |
| AKS-020 or AKS-029: the autoscaler cannot do its work | New replicas are measured after one to five minutes. Wait, and check again. |
| AKS-026: still no address after the repair | AKS tries again at least every five minutes, and a new role needs time as well. |
| AKS-033: the configuration stays `Non-Compliant` | `kubectl get kustomizations -A` shows why. With your own fork, check the branch and the path. |
| AKS-036: `az aks update` refuses the metrics options | Remove the preview extension: `az extension remove --name aks-preview`. |
| AKS-036: no numbers in Grafana | The first ones take five to ten minutes, and so do new roles. |
| AKS-038 or AKS-040: `InsufficientQuota` | Quota is per model and region. Choose another small model, or ask for quota in the portal. A lab of the last two days may [still hold it](cost-and-safety.md#how-a-lab-ends). |
| AKS-038 or AKS-040: the model answers 401 or 403 | The role is still on its way. Delete the Job after five minutes and apply it again. |
| `check` reports ERROR | It could not find out, for example because of an expired sign-in. It is not a verdict on your solution. |
| Exit code 5 or `CLEANUP_PENDING` | Azure has not finished. The expiry service keeps trying; `akslab destroy` can be repeated safely. |
| `CONFLICT` | Tags, name or registry disagree, so nothing is deleted. Inspect the group and follow the [manual procedure](cost-and-safety.md#emergency-manual-cleanup). |
| Local files are lost | `akslab cleanup --session <id>`; the ID is in the resource group name. |
