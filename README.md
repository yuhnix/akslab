# AKSLab

Practise AKS incidents on real infrastructure. AKSLab deploys a deliberately broken
Azure Kubernetes Service environment in **your own dedicated subscription**, gives
you a ticket, lets you investigate with your own tools, checks the result and
removes everything.

> [!WARNING]
> **Pre-release.** Everything that can be tested without Azure is tested. No
> scenario has been accepted on live Azure yet, so AKS-001 is marked `experimental`
> and there is no release. See [what is verified](#what-is-verified).

> [!IMPORTANT]
> Labs cost money while they exist: about EUR 2 for a two-hour session in West
> Europe, by estimate. Use a subscription that contains nothing else.

## Workflow

```console
$ akslab init --subscription <id> --tenant <id> --authorized-ip <your-ip>/32
$ akslab bootstrap                       # expiry service, required once
$ akslab doctor
$ akslab estimate aks-001 --ttl 2h
$ akslab start aks-001 --iac terraform   # or: --iac bicep; shows the cost and asks first
$ eval "$(akslab context --shell)"       # use az, kubectl, k9s, the portal, ...
$ akslab hint
$ akslab check
$ akslab destroy
```

| ID | Scenario | Level | Status |
|---|---|---|---|
| AKS-001 | The Forbidden Registry | beginner | experimental |

## Safety in short

- Every command works on one enrolled subscription and tenant; anything else fails.
- `start` refuses to run without a healthy **cloud-side** expiry service, which
  removes expired labs even when your computer is off.
- A resource group is deleted only when the session registry, its exact name, its
  tags and a random nonce all agree.
- Every deployment shows its estimate first and needs approval. A lifetime cannot
  be extended.

Details, limits and the emergency procedure: [cost and safety](docs/cost-and-safety.md).

## Install

Linux and WSL2, from source, with Go 1.26 or later:

```console
$ make build && ./bin/akslab --help
```

Then follow [getting started](docs/getting-started.md).

## What is verified

| | Offline | Live Azure |
|---|---|---|
| CLI, session states, cost math, ownership checks | tested | start and destroy, once per backend |
| Terraform and Bicep: valid, same inputs, same key settings | tested | each deployed once (2026-12-25) |
| Fault, validation, forbidden workarounds | simulated | fault and pre-repair score (15/100) shown; repair and workarounds **not yet** |
| Expiry service: script against simulated Azure, registry against Azurite | tested | installed and sweeping; removal of an expired lab **not yet** |
| Real cost compared with the estimate | – | **not yet** |

`make check` runs everything offline. The live run is described in
[CONTRIBUTING](CONTRIBUTING.md#live-acceptance).

## Documentation

[Getting started](docs/getting-started.md) ·
[Cost and safety](docs/cost-and-safety.md) ·
[Troubleshooting](docs/troubleshooting.md) ·
[Architecture](docs/architecture.md) ·
[Scenario authoring](docs/scenario-authoring.md) ·
[Decisions](docs/adr/README.md)

License: [Apache-2.0](LICENSE). AKSLab is not affiliated with Microsoft.
