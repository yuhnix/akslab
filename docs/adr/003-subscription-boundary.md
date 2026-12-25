# ADR-003: Subscription boundary

Status: Accepted  
Date: 2026-12-25

## Context

Working in the wrong subscription is the worst possible failure.

## Decision

One explicitly enrolled subscription and tenant. `--subscription` can only confirm it. The ARM client refuses other paths, and the token's tenant is checked. There is no mode for existing clusters.

## Consequences

People with several lab subscriptions need separate configuration files.
