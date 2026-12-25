# ADR-004: Terraform and Bicep parity

Status: Accepted; live parity unproven  
Date: 2026-12-25

## Context

Both backends must give the same exercise.

## Decision

Shared inputs, one output schema, same checks. The engine owns everything that is not infrastructure. Cleanup deletes resource groups for both, so it does not depend on IaC state. The bootstrap backend cannot be switched without uninstalling.

## Consequences

Contract tests compare names and key settings. They do not prove that Azure behaves the same; only live acceptance does.
