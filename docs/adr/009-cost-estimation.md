# ADR-009: Cost estimation

Status: Accepted  
Date: 2026-12-25

## Context

Users must see the cost before they agree.

## Decision

Prices come from the Azure Retail Prices API in EUR, matched to a versioned profile per scenario. Ambiguous or missing mandatory prices block the launch. Tax is an estimate set in the configuration.

## Consequences

An estimate, not a quote. Meter names change now and then; then the profile needs an update and launches stop until it has one.
