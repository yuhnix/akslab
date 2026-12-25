# ADR-007: Scenario distribution

Status: Accepted  
Date: 2026-12-25

## Context

Scenarios run with the user's Azure rights.

## Decision

All content is embedded in the binary with `go:embed`. A session stores the hash of its scenario.

## Consequences

No version mismatch and no remote code. A content fix needs a new release. Community scenarios need review and isolation first.
