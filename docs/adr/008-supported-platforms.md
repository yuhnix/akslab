# ADR-008: Supported platforms

Status: Accepted  
Date: 2026-12-25

## Context

File permissions, process handling and kubeconfig paths differ per system.

## Decision

Linux and WSL2 first (amd64 and arm64). Since 2026-12-28 also macOS on Apple silicon, tested in CI on a Mac. Windows follows after tests; Macs with an Intel processor are not planned, because Apple no longer makes them. No browser interface (superseded by [ADR-012](012-browser-interface.md)).

## Consequences

The code avoids needless Linux assumptions, but other platforms are not built or supported. The macOS build has no Apple certificate, so a user has to allow it once. It must keep its Go build ID: the linker derives the UUID from it, and macOS 26 refuses programs without one.
