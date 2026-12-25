# Troubleshooting

Start with `akslab doctor`; it names the blocker and the remedy. `--verbose` shows
diagnostics with credentials removed.

| Symptom | Cause and remedy |
|---|---|
| `not signed in` or a token error | `az login --tenant <tenant>`. The account must see the enrolled subscription. |
| Token belongs to another tenant | The configuration names a different tenant than your sign-in. AKSLab stops on purpose. |
| `kubelogin` missing | `az aks install-cli`, and make sure its directory is on your `PATH`. |
| Permissions missing: `roleAssignments/write` | Contributor is not enough. Ask for Role Based Access Control Administrator as well. |
| Not enough quota | Many new subscriptions have no Dasv5 quota but do have Dasv6: run `akslab init --force ... --vm-size Standard_D4as_v6`. Otherwise request vCPUs in the portal. AKSLab does not silently pick another VM size. |
| Expiry service: heartbeat too old | See the jobs of `aa-akslab-janitor` in `rg-akslab-control`. `akslab bootstrap` updates it and runs a new check. |
| Expiry service: other runbook version | You updated AKSLab. Run `akslab bootstrap` again. |
| Bootstrap waits long on the first run | New role assignments need several minutes to work. It retries by itself. |
| `another session is active` | `akslab status`. If it was started elsewhere: `akslab cleanup --session <id>`. |
| `kubectl`: Forbidden right after start | Your cluster role is still propagating. Wait a few minutes. |
| `kubectl`: connection timed out | Your IP address changed and is no longer in `authorizedIpRanges`. |
| The fault could not be demonstrated | The cluster could already pull the image, usually through a broad role inherited from the subscription. AKSLab removes the session, because the exercise would be meaningless. |
| `check` still fails after a correct repair | Role assignments take minutes to propagate, and the kubelet backs off. Restart the rollout and check again. |
| `check` reports ERROR | It could not find out, for example because of an expired sign-in. It is not a verdict on your solution. |
| Exit code 5 or `CLEANUP_PENDING` | Azure has not finished. The expiry service keeps trying; `akslab destroy` can be repeated safely. |
| `CONFLICT` | Tags, name or registry disagree, so nothing is deleted. Inspect the group and follow the [manual procedure](cost-and-safety.md#emergency-manual-cleanup). |
| Local files are lost | `akslab cleanup --session <id>`; the ID is in the resource group name. |
