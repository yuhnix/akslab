# ADR-011: Building blocks for more scenarios

Status: Accepted; live proof pending  
Date: 2026-12-25

## Context

AKS-002 to AKS-010 need disks, vaults, extra nodes, private networks, firewalls and an older Kubernetes version. The rules stay: no scripts in scenarios, no unpriced resources, no unsafe removal.

## Decision

- Scenarios stay declarative. Each need became a typed setup operation, starting condition or check in Go.
- One cluster module with optional inputs serves all scenarios; the defaults are the AKS-001 baseline. Pricing profiles are composed from parts.
- Most scenarios use one 4-vCPU system node. Everything a learner adds has the 2-vCPU size of the same series, so all scenarios fit in 8 vCPUs. Approving the larger size approves the smaller one.
- A private cluster is examined through Azure and one fixed probe on a session VM. The workstation gets no tunnel.
- Firewall scenarios use the Basic tier and remain refused until the user allows expensive profiles.
- Two kinds of objects outside the scenario namespace are allowed since AKS-024 and AKS-025, because real incidents live there: the ConfigMap for DNS settings, and a webhook that is limited to the scenario namespace. The whole cluster is disposable, and the restrictions are checked before anything is applied.
- The application reports its own health, and a check compares it with the original definition.

## Consequences

A learner can only fail a check through an observed outcome, whichever tool made the change. AKSLab cannot see what happened in between: AKS-007 does not measure downtime during the upgrade. Limits of Azure itself, such as propagation time and firewall behaviour, are only proven by live acceptance.
