# Changelog

## Unreleased

First implementation. Not accepted on live Azure.

- CLI with `init`, `doctor`, `bootstrap`, `list`, `describe`, `estimate`, `start`,
  `status`, `challenge`, `context`, `hint`, `check`, `solution`, `reset`, `destroy`
  and `cleanup`.
- Terraform and Bicep backends with one input and output contract.
- Cloud-side expiry service with a session registry.
- Retail estimates in EUR from the Azure Retail Prices API.
- Fixed: installing the expiry service again after an uninstall failed with "A jobSchedule
  with same id already exists".
- `akslab web`: an optional browser interface on the loopback address. It can also install,
  update and check the expiry service, and shows official Azure and Kubernetes icons.
- A tutorial, AKS-014: a customer with nothing in Azure wants a cluster, and the learner
  builds it step by step from an empty resource group. `destroy` now also waits for node
  resource groups with a name of the learner's choosing.
- Customer requests, a new kind of scenario in which nothing is broken: AKS-011 (shared
  storage), AKS-012 (automatic updates in a maintenance window) and AKS-013 (a fixed
  public address for one partner).
- Eighteen more scenarios, AKS-015 to AKS-032. Twelve incidents: a Service without Pods, memory
  limits, quotas, a full disk, network policies, autoscaling, Kubernetes roles, health
  probes, network security groups, cluster DNS, admission webhooks and internal load
  balancers. Six customer requests: a nightly job, a limited namespace, autoscaling, a copy
  of a disk, vault secrets as files and availability zones.
- Six tutorials about advanced setups, AKS-033 to AKS-038: GitOps with Flux, the Istio add-on,
  Cilium with rules about names and HTTP, managed Prometheus and Grafana, an MCP server, and
  an AI agent with Azure OpenAI. AKSLab deploys the cluster; the learner adds the rest.
- Clusters can enforce network policies, with Azure CNI powered by Cilium.
- Ten other scenarios, AKS-001 to AKS-010, all `experimental`: registry access, disks, node
  pools, workload identity, address space, namespace access, upgrades, private
  clusters, firewall egress and hub-and-spoke networks.
- Scenarios can use a private cluster, extra 2-vCPU nodes or VMs, a key vault, a
  firewall and the previous Kubernetes minor version. Approving a D4as size also
  approves the D2as size of the same series.
- `akslab web` has a button for light and dark mode, and leads from the hints and the result
  to the complete solution. In the terminal the last hint does so too.

Schema versions: scenario `akslab.io/v1alpha1`, outputs 1, report 1, registry 1.
