# ADR-013: Tutorials in which the learner builds the cluster

Status: Accepted; live proof pending  
Date: 2026-12-25

## Context

Every scenario so far starts with a cluster that a backend deployed. A beginner also wants to build one from nothing. AKSLab works in one enrolled subscription and must be able to price and remove everything.

## Decision

- With `startsEmpty`, AKSLab creates only the tagged session group, authorizes the expiry service on it and stops there. An empty resource group stands in for an empty subscription. There is no backend, so parity does not apply.
- The names of the network, identity, cluster and node resource group are fixed at the start. `akslab context` shows them and the checks look for them; the tool that creates them is free.
- The estimate covers what the steps ask for, for the whole lifetime, and needs the same approval. AKSLab cannot stop a learner from building something larger, but the check refuses it.
- `steps.md` has one section per check, with the same title. A step is done when its check and all earlier ones pass. The browser shows one step at a time, `akslab challenge` the current one.
- The first check that sees the cluster authorizes the expiry service on the node group, as `start` does for other scenarios.
- `destroy` also waits for every other resource group that a cluster of the session manages. It names such a group but never deletes it, because AKSLab did not choose its name.

- (2026-12-26) Tutorials about additions to a cluster do not begin empty: a backend deploys the cluster, and the steps start where they become interesting. They use only add-ons that Azure supports, no charts installed by hand. AKS-033 lets Flux read this public repository, so that nobody needs a repository of their own.

## Consequences

A cluster that is never checked depends on AKS to remove its own node group after the session group is deleted. That is how AKS works, but the expiry service cannot step in then. What a learner creates outside the session group is not removed; the assignment says so.
