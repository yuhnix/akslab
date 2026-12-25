# ADR-002: CLI and SDK versions

Status: Accepted  
Date: 2026-12-25

## Context

The CLI must drive ARM, Table Storage and Kubernetes. The Azure management SDKs are one large module per service.

## Decision

Go 1.26, Cobra, client-go, azidentity and aztables. ARM calls go through a small client on the `azcore` pipeline with explicit API versions. azurerm is pinned to `~> 5.16` with a lock file.

## Consequences

Fewer dependencies, and one place where the subscription boundary and redaction are enforced. API versions must be reviewed by hand. client-go stays at 0.37 until the project moves to Go 1.27.
