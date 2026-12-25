# ADR-005: Independent expiry service

Status: Accepted; needs live proof  
Date: 2026-12-25

## Context

Labs must end when the workstation is gone. A function app or container needs more resources and more upkeep.

## Decision

An Azure Automation runbook, hourly, with a managed identity and a Table Storage registry with Entra access only. It uses REST without modules. Delete rights are granted per session group. The engine publishes the same runbook for both backends.

## Consequences

Expiry can be about an hour late, which the estimate includes. Contributor per session group is broader than needed; a narrower role follows after live tests. Automation must be available.
