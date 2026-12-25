# ADR-010: Learner access

Status: Accepted  
Date: 2026-12-25

## Context

Learners need real tools, and AKSLab must not hand out credentials.

## Decision

Each session gets its own kubeconfig without credentials; it calls `kubelogin` with the Azure CLI sign-in. The endpoint is compared with the cluster's ARM record. The learner is cluster administrator of the disposable cluster.

## Consequences

`kubelogin` is a prerequisite. The admin role is broader than AKS-001 needs; it lets learners investigate nodes and events freely.
