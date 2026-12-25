# Getting started

## 1. What you need

- Linux or WSL2.
- **A dedicated Azure subscription** with nothing else in it, pay-as-you-go or
  another type with at least 8 free vCPUs of the Dasv5 or Dasv6 family in your region.
  With only Dasv6 quota, add `--vm-size Standard_D4as_v6` to `init`. Every scenario
  fits in 8 vCPUs.
- On that subscription: **Owner**, or Contributor plus Role Based Access Control
  Administrator. Contributor alone is not enough, because AKSLab creates role
  assignments for the janitor and for your access to the lab cluster.
- Azure CLI, `kubectl` and `kubelogin` (`az aks install-cli` installs the last two).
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
`~/.config/akslab/config.yaml`.

## 3. Install the expiry service

```console
$ akslab bootstrap            # --iac terraform is possible as well
$ akslab doctor
```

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
hints and `akslab solution` the answer. `akslab reset` starts over with a new
deployment, at a new cost.

`akslab list` shows the other scenarios. Two things to know beforehand:

- AKS-004 needs the provider `Microsoft.KeyVault`: `az provider register -n Microsoft.KeyVault`.
- AKS-009 and AKS-010 need `allowExpensiveProfiles: true` under `safety` in
  `config.yaml`, and the Azure CLI extension `azure-firewall`.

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
