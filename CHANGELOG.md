# Changelog

Versions follow [Semantic Versioning](https://semver.org/). Before 1.0, a new version may change
commands, files and scenarios. What has been tried on live Azure, and what has not, is in the
[README](README.md#what-is-verified).

## 0.9.0-beta.2 (2026-12-28)

### Added

- Six labs about machine learning, without graphics processors. The tutorials AKS-039 (an MLOps
  pipeline: train, judge, serve and roll back a model) and AKS-040 (RAG: an assistant that
  answers from your own documents, with Azure OpenAI), the incidents AKS-041 and AKS-042, and
  the customer requests AKS-043 and AKS-044.
- A download for Macs with Apple silicon. It is not signed with an Apple certificate; the
  [README](README.md#quick-start) tells how to allow it.

### Changed

- The README and `akslab --help` describe all kinds of labs, not only incidents.

## 0.9.0-beta.1 (2026-12-27)

The first version to download. It has the scope intended for 1.0; what is missing is proof on live
Azure, so every scenario is still `experimental`.

### Added

**Scenarios**: from 1 to 38.

- Twenty-one incidents and tasks, in which something is broken or must be built or maintained:
  AKS-002 to AKS-010 about disks, node pools, workload identity, address space, access,
  upgrades, private clusters, firewalls and hub-and-spoke networks, and AKS-015 to AKS-026
  about Services, memory, quotas, network policies, autoscaling, roles, probes, security groups,
  DNS, webhooks and internal load balancers.
- Nine customer requests, in which nothing is broken: AKS-011 to AKS-013 and AKS-027 to
  AKS-032, such as shared storage, a maintenance window, a nightly job and availability zones.
- Seven tutorials with explained steps that are checked one by one. In AKS-014 you build a
  cluster from an empty resource group. AKS-033 to AKS-038 cover GitOps with Flux, Istio, Cilium,
  managed Prometheus and Grafana, an MCP server, and an AI agent with Azure OpenAI.

**Web interface**: `akslab web`, on your own computer only.

- Do a whole lab in the browser: choose, approve the cost, start, read the ticket, check, destroy.
- Install, update and check the expiry service.
- Light and dark mode.
- Hints and results lead to the complete solution. In the terminal, the last hint does so too.

**Labs**

- Private clusters, network policies with Cilium, extra node pools and VMs, key vaults,
  firewalls, and the previous Kubernetes minor version.
- Prices for these, and a separate permission in the configuration for expensive ones.

**Documentation**

- Requirements, installation and first steps at the top of the README.
- A clear notice that use is at your own risk and that costs are estimates.

### Changed

- Approving a D4as VM size also approves the D2as size of the same series.
- `destroy` also waits for node resource groups with a name that the learner chose.

### Fixed

- Installing the expiry service again after an uninstall failed with "A jobSchedule with same id
  already exists".

### Upgrading

Destroy a running lab before you install this version. A session belongs to the version of the
scenario it was started with.

## 0.1.0 (2026-12-25, source only)

- CLI with `init`, `doctor`, `bootstrap`, `list`, `describe`, `estimate`, `start`, `status`,
  `challenge`, `context`, `hint`, `check`, `solution`, `reset`, `destroy` and `cleanup`.
- Terraform and Bicep backends with one input and output contract.
- An expiry service in Azure that removes labs when their time is up.
- Estimates in EUR from the Azure Retail Prices API.
- AKS-001, The Forbidden Registry.
