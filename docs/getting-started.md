# Getting started

## 1. What you need

- Linux, WSL2 or a Mac with Apple silicon, and a [download or your own build of AKSLab](../README.md#quick-start).
- **A dedicated Azure subscription** with nothing else in it, pay-as-you-go or
  another type with at least 8 free vCPUs of the Dasv5 or Dasv6 family in your region.
  With only Dasv6 quota, add `--vm-size Standard_D4as_v6` to `init`. Every scenario
  fits in 8 vCPUs.
- On that subscription: **Owner**, or Contributor plus Role Based Access Control
  Administrator. Contributor alone is not enough, because AKSLab creates role
  assignments for the janitor and for your access to the lab cluster.
- Azure CLI, `kubectl` and `kubelogin` (`sudo az aks install-cli` installs the last two).
- Terraform 1.9 or later (tested with 1.17) for `--iac terraform`, or `az bicep install` for `--iac bicep`.

## 2. Enroll the subscription

```console
$ az login --tenant <tenant-id>
$ akslab init --subscription <subscription-id> --tenant <tenant-id> --authorized-ip <your-ip>/32
```

This creates only a local file. AKSLab never picks "the current subscription" by
itself. Leaving out `--authorized-ip` opens the lab API server to every address,
although it still requires an Entra sign-in.

Region, allowed VM sizes, lifetimes and cost limits are in
`~/.config/akslab/config.yaml`; on a Mac in
`~/Library/Application Support/akslab/config.yaml`.

## 3. Install the expiry service

```console
$ akslab bootstrap            # --iac terraform is possible as well
$ akslab doctor
```

Or run `akslab web` and open **Expiry service**, which does the same as `bootstrap`.

It shows what it creates, what that costs per month and which permissions it gets,
and asks for approval. These resources **stay** until you remove them. Add
`--budget 25 --budget-email you@example.com` for a budget alert. If `doctor` reports
an unregistered resource provider, it prints the command that registers it.

## 4. Do a lab

```console
$ akslab start aks-001 --iac bicep --ttl 2h
```

The first live deployment took 5 minutes; allow up to 20. That time counts towards the lifetime.
Afterwards:

```console
$ akslab challenge                   # the ticket
$ eval "$(akslab context --shell)"   # KUBECONFIG, RESOURCE_GROUP, CLUSTER, REGISTRY, ...
$ kubectl get pods
$ akslab check
```

Your own `~/.kube/config` is not touched. `akslab hint` gives the next of three
hints and `akslab solution` the complete answer, with the commands for every step. `akslab reset` starts over with a new
deployment, at a new cost.

`akslab list` shows the other scenarios. Two things to know beforehand:

- AKS-004 and AKS-031 need the provider `Microsoft.KeyVault`: `az provider register -n Microsoft.KeyVault`.
- AKS-009 and AKS-010 need `allowExpensiveProfiles: true` under `safety` in
  `config.yaml`, and the Azure CLI extension `azure-firewall`.

### Build a cluster yourself

AKS-014 starts with an empty resource group. You make the network, identity and cluster,
and put a web page online, in six steps. No backend is needed: `akslab start aks-014`.
`akslab check` checks your work, and `akslab challenge` then shows the next step. In the
browser you see the explanation, commands and result of each step together.

### Advanced tutorials

AKS-033 to AKS-040 work the same way, but AKSLab deploys the cluster first, so they need
`--iac`. `--ttl 3h` gives enough time. Some use services that a new subscription has not
registered; `doctor` and `start` name them:

| Tutorial | Also needed |
|---|---|
| AKS-033 | Provider `Microsoft.KubernetesConfiguration` |
| AKS-036 | Providers `Microsoft.Monitor`, `Microsoft.Dashboard`, `Microsoft.Insights` and `Microsoft.AlertsManagement`; `--accept-cost`; no CLI extension `aks-preview` |
| AKS-038 | Provider `Microsoft.CognitiveServices`, and quota for a small Azure OpenAI model |
| AKS-040 | The same, and quota for the embedding model `text-embedding-3-small` |

### In the browser

```console
$ akslab web            # http://127.0.0.1:8321; --port 9000 if 8321 is taken
```

Open the complete printed address, including the part after `#`. You can install the
expiry service, pick a scenario, review its price, start it, read the ticket and
hints, check your work and destroy the lab. `init`, `doctor`, `reset`, `cleanup` and
`bootstrap --uninstall` remain commands. You can switch between the page and the
commands at any time; both show the same session.

- The address contains a secret for this run. Anyone who has it and can reach your
  computer's loopback address can use your lab, so do not share it. A new tab needs
  the full address again.
- Closing the page changes nothing. Ctrl-C in the terminal stops the page, not the
  lab. During a start, Ctrl-C cancels it and waits until the created resources are
  removed.

## 5. Clean up

```console
$ akslab destroy
```

It returns success only after Azure confirms that both resource groups are gone. If
it ends with exit code 5, the expiry service keeps trying; check `akslab status`.

## 6. Remove AKSLab

```console
$ akslab bootstrap --uninstall
$ rm -r ~/.config/akslab ~/.local/share/akslab
```

On a Mac, both are in one directory: `rm -r ~/Library/"Application Support"/akslab`.

## In scripts

`--json` prints one document, `{"schemaVersion": 1, "kind": ..., "data": ...}`.
Without a terminal, changes need `--yes`; an estimate above your limits also needs
`--accept-cost`. No flag switches off the subscription, ownership or expiry checks.

| Exit code | Meaning |
|---|---|
| 0 | success |
| 1 | operational failure |
| 2 | invalid input |
| 3 | blocked by a preflight or safety check, or not approved |
| 4 | validation failed |
| 5 | cleanup incomplete |
