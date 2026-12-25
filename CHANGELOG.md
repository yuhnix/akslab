# Changelog

## Unreleased

First implementation. Not accepted on live Azure.

- CLI with `init`, `doctor`, `bootstrap`, `list`, `describe`, `estimate`, `start`,
  `status`, `challenge`, `context`, `hint`, `check`, `solution`, `reset`, `destroy`
  and `cleanup`.
- Terraform and Bicep backends with one input and output contract.
- Cloud-side expiry service with a session registry.
- Retail estimates in EUR from the Azure Retail Prices API.
- `akslab web`: an optional browser interface on the loopback address.
- Ten scenarios, AKS-001 to AKS-010, all `experimental`: registry access, disks, node
  pools, workload identity, address space, namespace access, upgrades, private
  clusters, firewall egress and hub-and-spoke networks.
- Scenarios can use a private cluster, extra 2-vCPU nodes or VMs, a key vault, a
  firewall and the previous Kubernetes minor version. Approving a D4as size also
  approves the D2as size of the same series.

Schema versions: scenario `akslab.io/v1alpha1`, outputs 1, report 1, registry 1.
