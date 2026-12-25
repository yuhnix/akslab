# ADR-006: AKS profile

Status: Accepted  
Date: 2026-12-25

## Context

The baseline should be realistic and cheap.

## Decision

Free tier, two Standard_D4as_v5 (or, chosen explicitly, Standard_D4as_v6) Ubuntu system nodes with 64 GB managed disks, Azure CNI overlay, Entra with Azure RBAC, no local accounts, no paid add-ons, automatic upgrades off.

## Consequences

About EUR 2 per two-hour session by estimate. There is no control-plane SLA, which is fine for a lab. The size needs 8 free vCPUs.
