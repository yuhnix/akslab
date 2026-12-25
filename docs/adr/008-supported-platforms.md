# ADR-008: Supported platforms

Status: Accepted  
Date: 2026-12-25

## Context

File permissions, process handling and kubeconfig paths differ per system.

## Decision

Linux and WSL2 first (amd64 and arm64). Windows and macOS follow after tests. No browser interface (superseded by [ADR-012](012-browser-interface.md)).

## Consequences

The code avoids needless Linux assumptions, but other platforms are not built or supported.
