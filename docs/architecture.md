# Architecture

```text
 workstation                                   enrolled subscription
 ┌───────────────────────────────┐             ┌──────────────────────────────────────┐
 │ akslab (CLI)                  │   ARM       │ rg-akslab-control       (persistent) │
 │  engine ── safety, session    │────────────▶│   Automation: hourly janitor         │
 │   ├─ pricing  (retail API)    │   Table     │   Table: session registry + heartbeat│
 │   ├─ registry ────────────────│────────────▶│                                      │
 │   ├─ providers: terraform|bicep             │ rg-akslab-<id>          (disposable) │
 │   ├─ fault, validation        │────────────▶│   AKS and what the scenario needs    │
 │   └─ kubernetes               │   kube API  │ rg-akslab-<id>-nodes  (owned by AKS) │
 └───────────────────────────────┘             └──────────────────────────────────────┘
```

| Package | Responsibility |
|---|---|
| `cli` | commands, approval, output, exit codes |
| `web` | browser interface on 127.0.0.1; calls the engine through `cli` |
| `engine` | order of operations for every command |
| `safety` | names, ownership, launch policy, redaction |
| `session`, `store` | state machine; atomic, private, locked local files |
| `registry` | cloud-side session records with optimistic concurrency |
| `providers` | one interface, two backends; inspects every plan before applying it |
| `azure` | small ARM client that refuses paths outside the enrolled subscription |
| `kubernetes`, `manifest` | endpoint verification, restricted manifests with a few placeholders, observations |
| `fault`, `validation` | allow-listed operations and check types used by scenarios |
| `catalog`, `schema`, `pricing`, `config`, `execx` | content, contracts, estimates, settings, external tools |

## Start

The order is the safety design:

1. Preflight: sign-in, permissions, quota, estimate, healthy janitor, no open session.
2. Approval.
3. Register the session in the cloud, then look again for a competing session.
4. Create the tagged resource group and authorize the janitor on it.
   **From here on, expiry works without the workstation.**
5. Plan with the chosen backend. The plan is refused if it deletes, replaces or
   touches anything outside the session group. Apply exactly that plan.
6. Verify the outputs against Azure and authorize the janitor on the node group.
7. Run the scenario's setup, such as importing an image, storing a random secret in a
   vault or deploying the application, and prove that the starting state exists for
   the intended reason. Otherwise the session is removed.

A failure or Ctrl-C after step 3 starts cleanup with its own time limit.

## Ownership

Deletion needs all of: an open registry record for this subscription and tenant,
names derived from the session ID, matching `akslab-*` tags with the session's nonce
and, for the node group, `managedBy` pointing to a cluster in the session group. The
janitor additionally needs its role on that specific group.

The CLI writes `DESTROYED` only after Azure answers 404 for both groups and lists no other
group that a cluster of the session manages.

A key vault stays recoverable for seven days after its group is gone. `destroy` and
`cleanup` purge it, but only if its former ID lies in the session group. The janitor
does not: its role covers the session group alone. The vault then disappears by itself.

## Scenarios without a reachable cluster

A private cluster has no address that the workstation can reach. For such a scenario
the engine never connects to Kubernetes. Setup and checks read Azure, and look from
inside with a fixed probe script on a session VM (Azure Run Command).

## Tutorials

With `startsEmpty` (AKS-014), step 5 is left to the learner. The engine fixes the names, proves that
the group is empty and hands over. A check connects to the cluster only if it exists, and
then also authorizes the janitor on the node group. See [ADR-013](adr/013-tutorials.md).

## Contract between the backends

Inputs are camelCase; Terraform receives them in snake_case, and Bicep takes
subscription, tenant and resource group from its deployment scope. Both return one
`akslab` output that must match `schemas/outputs-v1.schema.json`. The schema rejects
unknown fields, so a credential cannot slip into the outputs.

The engine, not the backends, creates the session group, publishes the runbook and
injects the fault, so these steps cannot differ. Bicep cannot inline runbook content.

There is no free-form input for scenario parameters: it would bypass the contract
check.
