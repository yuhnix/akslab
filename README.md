# AKSLab

Practise AKS incidents on real infrastructure. AKSLab deploys a deliberately broken
Azure Kubernetes Service environment in **your own dedicated subscription**, gives
you a ticket, lets you investigate with your own tools, checks the result and
removes everything.

> [!WARNING]
> **Pre-release.** Everything that can be tested without Azure is tested. No
> scenario has been accepted on live Azure yet, so all are marked `experimental` and
> there is no release. AKS-002 to AKS-014 have never been deployed at all. See
> [what is verified](#what-is-verified).

> [!IMPORTANT]
> Labs cost money while they exist: by estimate EUR 1 to 4 for a session in West
> Europe. Use a subscription that contains nothing else.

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

Prefer a browser? `akslab web` offers the same steps on a page that only your own
computer can open. You still investigate and repair with your own tools.

| ID | Scenario | Topic | Kind | Level | Estimate |
|---|---|---|---|---|---|
| AKS-001 | The Forbidden Registry | identity | incident | beginner | EUR 2.10 |
| AKS-002 | Stuck Disk | storage | incident | beginner | EUR 1.00 |
| AKS-003 | Wrong Pool | scheduling | build | beginner | EUR 1.90 |
| AKS-004 | Secrets Without Secrets | identity | incident | intermediate | EUR 1.00 |
| AKS-005 | Address Space Pressure | networking | day-2 | intermediate | EUR 1.90 |
| AKS-006 | Who Can Deploy? | identity | build | intermediate | EUR 1.00 |
| AKS-007 | The Blocked Upgrade | operations | day-2 | intermediate | EUR 2.00 |
| AKS-008 | Private and Unreachable | networking | incident | advanced | EUR 1.40 |
| AKS-009 | No Way Out | networking | incident | advanced | EUR 2.90 |
| AKS-010 | Hub-Spoke Platform | networking | build | advanced | EUR 4.10 |
| AKS-011 | One Folder for All | storage | request | beginner | EUR 1.00 |
| AKS-012 | Only on Sunday Night | operations | request | intermediate | EUR 1.00 |
| AKS-013 | Partners Only | networking | request | intermediate | EUR 1.00 |
| AKS-014 | Your First Cluster | operations | tutorial | beginner | EUR 1.30 |

In an *incident* something is broken. In a *request* everything works, and a customer
wants something new: you choose the design, and the running application must stay healthy.
The *tutorial* starts with an empty resource group: you build the cluster yourself, in six
explained steps that are checked one by one. New to AKS? Begin there, with `akslab web`.

Estimates are for a lifetime of two hours, or three for AKS-007, AKS-010 and
AKS-014 (`--ttl 3h`), in West Europe on 25 December 2026, including 21% tax and a cleanup margin. AKS-009 and
AKS-010 contain a firewall and are refused until you
[allow expensive profiles](docs/cost-and-safety.md#limits).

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
| Browser interface: access, approval, one operation at a time | tested with a simulated lab | **not yet** |
| CLI, session states, cost math, ownership checks | tested | start and destroy, once per backend, with AKS-001 |
| Terraform and Bicep: valid, same inputs, same key settings | tested | AKS-001 deployed once per backend (2026-12-25); the others **not yet** |
| AKS-001: fault, validation, forbidden workarounds | simulated | fault and pre-repair score (15/100) shown; repair and workarounds **not yet** |
| AKS-002 to AKS-014: the same | simulated | **not yet** |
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
