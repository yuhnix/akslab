# AKSLab

Learn Azure Kubernetes Service by doing, on real infrastructure. In 44 labs you repair
incidents, build what a customer asks for, keep a platform running, and follow tutorials: from
your first cluster to GitOps, service mesh, observability, AI agents, MLOps and RAG.

AKSLab deploys the lab in **your own dedicated subscription**, gives you a ticket or explained
steps, lets you work with your own tools, checks the result and removes everything.

> [!WARNING]
> **Beta.** Everything that can be tested without Azure is tested. No scenario has passed
> the full acceptance on live Azure yet, so all are marked `experimental`. Only AKS-001 and
> AKS-014 have been deployed at all. See
> [what is verified](#what-is-verified).

> [!IMPORTANT]
> **Use AKSLab at your own risk.** Labs cost money while they exist: by estimate EUR 1 to 4
> for most sessions in West Europe. Every cost shown is an **estimate and can be far off**: your
> Azure invoice decides, and you pay it. Check the cost in the Azure portal, and that a lab is
> really gone afterwards. Use a subscription that contains nothing else.

## Requirements

You need Linux, WSL2 or a Mac with Apple silicon (macOS 12 or later; [new, and not tried with a
lab yet](#what-is-verified)). A [download](https://github.com/yuhnix/akslab/releases) runs as it is.

**To build it yourself:**

| Tool | Version | |
|---|---|---|
| [Go](https://go.dev/doc/install) | 1.26 or later | `go version` |
| Git and `make` | any | in every Linux distribution; on a Mac: `xcode-select --install` |

That is enough to look through the scenarios with `akslab list` and
`akslab describe aks-001`. Node.js, Docker and a C compiler are not needed.

**To do labs**, also:

| What | Details |
|---|---|
| [Azure CLI](https://learn.microsoft.com/cli/azure/install-azure-cli) | tested with 2.94 |
| `kubectl` and `kubelogin` | `sudo az aks install-cli` installs both |
| Bicep **or** Terraform | `az bicep install`, or [Terraform](https://developer.hashicorp.com/terraform/install) 1.9 or later. One is enough; on the command line choose with `--iac bicep` or `--iac terraform` |
| A dedicated Azure subscription | with nothing else in it, and at least 8 free vCPUs of the Dasv5 or Dasv6 family |
| Rights on that subscription | Owner, or Contributor plus Role Based Access Control Administrator |

[Getting started](docs/getting-started.md) explains the subscription, permissions and first
lab in more detail. Something wrong? See [troubleshooting](docs/troubleshooting.md).

## Quick start

**1. Install**

Download the archive for your computer from the
[releases](https://github.com/yuhnix/akslab/releases):

| Computer | Archive |
|---|---|
| Linux or WSL2, Intel or AMD | `linux_amd64` |
| Linux or WSL2, ARM | `linux_arm64` |
| Mac with Apple silicon (M1 or later) | `macos_arm64`, in releases after 0.9.0-beta.1 |

In the directory of the download, with the name of your archive:

```console
$ tar xzf akslab_*_linux_amd64.tar.gz
$ mkdir -p ~/.local/bin                                 # or any other directory in your PATH
$ install akslab_*_linux_amd64/akslab ~/.local/bin/
$ akslab --version
```

Or build it from the source:

```console
$ git clone https://github.com/yuhnix/akslab.git && cd akslab
$ make build                                   # makes bin/akslab
$ mkdir -p ~/.local/bin                        # or any other directory in your PATH
$ install bin/akslab ~/.local/bin/
$ akslab --version
```

To update a build later: `git pull`, and repeat the commands from `make build` on. If `akslab` is not found,
`~/.local/bin` is not in your `PATH`.

**On a Mac**, three things differ:

- `~/.local/bin` is normally not in your `PATH`. Add it once, and open a new terminal:
  `echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc`
- The download is not signed with an Apple certificate, so macOS may refuse to open it. After
  checking it against `SHA256SUMS` (`shasum -a 256 akslab_*.tar.gz`), allow it with
  `xattr -d com.apple.quarantine ~/.local/bin/akslab`. Your own build does not need this.
- Some commands in the labs end with a `# comment`, which zsh does not accept when you paste it.
  Turn that on with `setopt interactive_comments`, also in `~/.zshrc` if you like. This applies to
  zsh on Linux too.

**2. Set up, once**

```console
$ az login --tenant <tenant-id>
$ az account list --output table         # shows the subscription and tenant IDs
$ akslab init --subscription <subscription-id> --tenant <tenant-id> --authorized-ip <your-public-ip>/32
$ akslab bootstrap                       # expiry service in Azure; or do this in the web interface
$ akslab doctor                          # is everything ready? if not, it says what to do
```

**3. Start**: run `akslab web` for the [web interface](#web-interface), or use the
[command line](#command-line). Both show the same session, so you can switch at any time.

## Web interface

```console
$ akslab web
Open http://127.0.0.1:8321/#<secret>

Press Ctrl-C to stop. A running lab stays until you destroy it or it expires.
```

Open the **complete** printed address, including the part after `#`. That secret is
new on every run; without it the page does not work.

![The labs, with the tutorial on top](docs/images/web-labs.png)

![Step 1 of the tutorial, with its explanation and commands](docs/images/web-tutorial.png)

*Shown with simulated data.*

| | |
|---|---|
| Port | 8321. Choose another with `akslab web --port 9000`; `--port 0` picks a free one |
| Reachable from | your own computer only (`127.0.0.1`); this cannot be changed |
| On a remote machine | run `ssh -L 8321:127.0.0.1:8321 <host>` and open the address locally |
| In the browser | install the expiry service, choose a scenario, approve its cost, start, ticket, steps, hints, check, solution, destroy |
| In your terminal | `az login`, `init`, `doctor`, `bootstrap --uninstall`, and the `az` and `kubectl` work of the lab itself |
| Light or dark | follows your system; the button at the top right switches, and this browser remembers it for this port |
| Stuck | *Hints* and *Result* also lead to the complete solution, with the commands for every step |
| Stopping | Ctrl-C stops the page, **not the lab**. Use *Destroy* to end the cost |

Do not share the address: whoever has the secret and can reach the port can use your lab.

## Command line

```console
$ akslab list
$ akslab estimate aks-001 --ttl 2h
$ akslab start aks-001 --iac terraform   # or: --iac bicep; shows the cost and asks first
$ akslab challenge                       # the ticket
$ eval "$(akslab context --shell)"       # then use az, kubectl, k9s, the portal, ...
$ akslab hint                            # still stuck: akslab solution
$ akslab check
$ akslab destroy
```

The first tutorial needs no `--iac`: `akslab start aks-014`. `akslab --help` lists every command.

## Scenarios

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
| AKS-015 | The Empty Menu Board | networking | incident | beginner | EUR 1.00 |
| AKS-016 | Month-End Crash | operations | incident | beginner | EUR 1.00 |
| AKS-017 | The Missing Replica | scheduling | incident | beginner | EUR 1.00 |
| AKS-018 | No Space Left | storage | incident | beginner | EUR 1.00 |
| AKS-019 | The Silent Tills | networking | incident | intermediate | EUR 1.00 |
| AKS-020 | The Autoscaler That Stands Still | scheduling | incident | intermediate | EUR 1.00 |
| AKS-021 | The Blind Status Board | identity | incident | intermediate | EUR 1.00 |
| AKS-022 | Restarted Too Soon | operations | incident | intermediate | EUR 1.00 |
| AKS-023 | After the Move | networking | incident | advanced | EUR 1.40 |
| AKS-024 | The Lost Database Name | networking | incident | advanced | EUR 1.00 |
| AKS-025 | Nothing New Starts | operations | incident | advanced | EUR 1.00 |
| AKS-026 | Waiting for an Address | identity | incident | advanced | EUR 1.10 |
| AKS-027 | Every Night at Two | scheduling | request | beginner | EUR 1.00 |
| AKS-028 | A Corner for Trainees | operations | request | beginner | EUR 1.00 |
| AKS-029 | Ready for Black Friday | scheduling | request | intermediate | EUR 1.00 |
| AKS-030 | A Copy to Practice On | storage | request | intermediate | EUR 1.00 |
| AKS-031 | The Password as a File | identity | request | advanced | EUR 1.00 |
| AKS-032 | One Datacenter Down | scheduling | request | advanced | EUR 1.90 |
| AKS-033 | GitOps with Flux | operations | tutorial | intermediate | EUR 1.30 |
| AKS-034 | Service Mesh with Istio | networking | tutorial | advanced | EUR 1.30 |
| AKS-035 | Network Security with Cilium | networking | tutorial | advanced | EUR 1.40 |
| AKS-036 | Observability with Prometheus and Grafana | operations | tutorial | intermediate | EUR 8.10 |
| AKS-037 | An MCP Server in AKS | identity | tutorial | intermediate | EUR 1.30 |
| AKS-038 | An AI Agent in AKS | identity | tutorial | advanced | EUR 1.30 |
| AKS-039 | An MLOps Pipeline | operations | tutorial | intermediate | EUR 1.30 |
| AKS-040 | RAG: Answers From Your Own Documents | operations | tutorial | advanced | EUR 1.30 |
| AKS-041 | The Forecast Nobody Trusts | operations | incident | intermediate | EUR 1.00 |
| AKS-042 | Confidently Wrong | operations | incident | advanced | EUR 1.00 |
| AKS-043 | A Fresh Model Every Monday | scheduling | request | intermediate | EUR 1.00 |
| AKS-044 | Not for Guests | networking | request | advanced | EUR 1.00 |

In an *incident* something is broken. In a *request* everything works, and a customer
wants something new: you choose the design, and the running application must stay healthy.
A *tutorial* explains everything, in steps that are checked one by one. New to AKS? Begin
with AKS-014, in the [web interface](#web-interface): you build a cluster yourself, from an
empty resource group. The tutorials from AKS-033 on start with a running cluster and add
something advanced to it.

AKS-039 to AKS-044 are about machine learning: training, judging and serving models (MLOps),
and answering questions from your own documents (RAG). They need no graphics processor. Only
AKS-040 uses models of Azure OpenAI.

Estimates are for a lifetime of two hours, or three for AKS-007, AKS-010 and all
tutorials (`--ttl 3h`), in West Europe on 25 and 26 December 2026, including 21% tax and a cleanup margin. AKS-009 and
AKS-010 contain a firewall and are refused until you
[allow expensive profiles](docs/cost-and-safety.md#limits). Most of the price of AKS-036 is the
monthly fee for one Grafana user, so it needs `--accept-cost` with the default limits.

## Safety in short

- Every command works on one enrolled subscription and tenant; anything else fails.
- `start` refuses to run without a healthy **cloud-side** expiry service, which
  removes expired labs even when your computer is off.
- A resource group is deleted only when the session registry, its exact name, its
  tags and a random nonce all agree.
- Every deployment shows its estimate first and needs approval. A lifetime cannot
  be extended.

Details, limits and the emergency procedure: [cost and safety](docs/cost-and-safety.md).

## What is verified

| | Offline | Live Azure |
|---|---|---|
| Browser interface: access, approval, one operation at a time | tested with a simulated lab | used once, on 2026-12-25 |
| CLI, session states, cost math, ownership checks | tested | start and destroy, once per backend, with AKS-001 |
| macOS on Apple silicon | builds; the tests and the download run on a Mac in CI | **not yet** |
| Terraform and Bicep: valid, same inputs, same key settings | tested | AKS-001 deployed once per backend (2026-12-25); the others **not yet** |
| AKS-014: the tutorial, from an empty group to a public web page, and its removal | simulated | done once, 100/100 (2026-12-25) |
| AKS-001: fault, validation, forbidden workarounds | simulated | fault and pre-repair score (15/100) shown; repair and workarounds **not yet** |
| AKS-002 to AKS-013: the same | simulated | **not yet** |
| AKS-015 to AKS-032: the same | simulated; eleven of them (015 to 017, 019 to 022, 025, 027 to 029) also on a local Kubernetes cluster, from the starting state to 100/100 with the commands in `solution.md` | **not yet** |
| AKS-033 to AKS-038: every step, with the manifests from `steps.md` | simulated; AKS-034 (with upstream Istio 1.30) and AKS-037 also on a local Kubernetes cluster to 100/100; the agent of AKS-038 there with a stand-in for the model; of AKS-035 and AKS-036 only the applications and manifests | **not yet** |
| AKS-039 to AKS-044: every step and solution, with the documented manifests | simulated; the programs also ran in local containers, with a stand-in for the models of AKS-040; a real Kubernetes API server accepted the manifests. Not on a complete cluster, so disks, schedules and the network policy of AKS-044 were not tried | **not yet** |
| Expiry service: script against simulated Azure, registry against Azurite | tested | installed, sweeping, uninstalled and installed again; removal of an expired lab **not yet** |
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

License: [Apache-2.0](LICENSE), except for the [product icons and font](NOTICE.md). AKSLab is
not affiliated with Microsoft or The Linux Foundation.
