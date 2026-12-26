# Scenario authoring

A scenario is a directory in `scenarios/` that is built into the binary. Copy
`aks-001-acr-auth` and look at `schemas/scenario-v1.schema.json`.

```text
scenario.yaml      metadata, limits, pricing profile, setup, checks (100 points)
challenge.md       the ticket: symptoms, constraints, no cause; or a customer's request
hints.md           sections "## Hint 1", "## Hint 2", ... from vague to specific
solution.md        cause, repair, why the shortcuts are wrong
terraform/ bicep/  same resources, same inputs, one output named akslab
manifests/         namespaced objects only
steps.md           only for a tutorial: see below
tests/             what is tested where
```

## Building blocks

| Setting in `prerequisites` or `spec` | Effect |
|---|---|
| `additionalNodes` | 2-vCPU nodes or VMs that come on top: in the quota check, and in the estimate through `aks-extra-nodes` or `lab-vm` |
| `kubernetesVersion: previousMinor` | starts one minor version behind |
| `privateCluster: true` | no connection to Kubernetes; setup and checks use Azure only |
| `startsEmpty: true` | only the resource group exists; `backends: [manual]`, no modules |

`internal/fault` has the setup operations and starting conditions, `internal/validation`
the check types, and `schemas/scenario-v1.schema.json` their parameters. A parameter
such as `identity: identity` names a key under `resources` in the output contract.

Optional modules exist in both languages: `cluster-identity`, `linux-vm` and
`firewall`. Module `aks-base` has an option `network_policy` for a cluster that enforces
network policies. Pricing profiles combine parts with `include`.

A manifest may contain only the kinds that `Decode` in `internal/kubernetes/workload.go`
lists, and only in the scenario namespace. There are two exceptions, both checked there: the
ConfigMap `coredns-custom`, followed by the operation `kubernetes.restartDNS`, and a
validating webhook whose name starts with `akslab-` and that selects only the scenario
namespace.

Manifests may use `${location}`, `${tenantId}`, `${image.<name>}` and
`${resource.<key>.<field>}`. Nothing else in the form `${...}` is allowed, so write
shell variables as `$name`.

An application that proves its own health writes one status line and a readiness probe
that prints it. The starting condition `podEvent` and the learner both read that line.
`kubernetes.workloadReady` then compares the Deployment with the original, so it
cannot be faked by changing the application.

## Tutorials

A tutorial has mode `tutorial` and `documents.steps`. Each check needs a section
`## <check title>` in `steps.md`, in the same order: first the explanation, then
`### Commands` with one way to do it. Let every check depend on the previous one. Failure
messages may say exactly what is missing. `TestTutorial` and the exercises in
`internal/validation` use the manifests from `steps.md`, so the text cannot drift from
the checks.

AKS-014 has `startsEmpty` and no backend. The other tutorials are deployed like any scenario
and must start healthy or with the condition `notDeployed`. For objects of add-ons, such as
those of Istio and Cilium, add the kind to `internal/kubernetes/custom.go`: it lists the fields
that checks read, and gives an empty list while the add-on is absent.

The folder `scenarios/aks-033-gitops/gitops` is read by clusters directly from GitHub. Changing
or moving it changes labs that are running.

## Rules

- **Declarative only.** Setup and checks choose from a list of operation types in
  `internal/fault` and `internal/validation`. No scripts. Add a type in Go, with
  tests, if you need one.
- **Check outcomes, not commands.** Every valid repair must reach 100 points. Every
  shortcut that weakens security must lose a required check.
- **Separate FAIL and ERROR.** A timeout or 403 says nothing about the learner's work.
- **No spoilers** in the title, challenge, check titles or failure messages.
- **Prove the start.** The last setup operation must establish the intended cause,
  not merely that something is broken. In mode `request` nothing may be broken: use
  the condition `workloadHealthy`.
- **Requests** state wishes in the customer's words and every judged requirement in the
  list below them, without naming the solution. One required check is that the
  application still works. If the request changes a volume, name it in the parameter
  `volume` of `kubernetes.workloadReady` and judge it in a check of its own.
- **Cost.** Every billable resource is in the pricing profile. Expensive profiles
  need `expensive: true` and are refused by default.
- **Cleanup.** Deleting the session group must remove everything. If a resource
  survives that, such as a soft-deleted vault or an assignment elsewhere, its
  removal must be designed and tested first.
- **Images** are pinned by digest, run as non-root and may be redistributed.

## From idea to `validated`

1. Write the challenge and the solution first.
2. Build one backend, then the other, and extend `test/contracts`.
3. Add an entry to `internal/validation/scenarios_test.go` with the untouched state,
   the reference repair, an alternative repair and every shortcut you can think of, and
   one to `internal/fault/fault_test.go` with states that look similar but are not the
   intended one. `internal/labtest` simulates the environment.
4. Write complete commands in the `bash` blocks of `solution.md`:
   `scripts/live-acceptance.sh` runs them as the reference repair. Add the ID to that script
   and to the workflow, and run `make check`. The status is now `experimental`.
5. Run live acceptance for both backends (see `CONTRIBUTING.md`) and compare the
   bill with the estimate. Only then change the status to `validated`.
