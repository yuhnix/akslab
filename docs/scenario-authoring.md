# Scenario authoring

A scenario is a directory in `scenarios/` that is built into the binary. Copy
`aks-001-acr-auth` and look at `schemas/scenario-v1.schema.json`.

```text
scenario.yaml      metadata, limits, pricing profile, setup, checks (100 points)
challenge.md       the ticket: symptoms, constraints, no cause
hints.md           sections "## Hint 1", "## Hint 2", ... from vague to specific
solution.md        cause, repair, why the shortcuts are wrong
terraform/ bicep/  same resources, same inputs, one output named akslab
manifests/         namespaced objects only
tests/             what is tested where
```

## Rules

- **Declarative only.** Setup and checks choose from a list of operation types in
  `internal/fault` and `internal/validation`. No scripts. Add a type in Go, with
  tests, if you need one.
- **Check outcomes, not commands.** Every valid repair must reach 100 points. Every
  shortcut that weakens security must lose a required check.
- **Separate FAIL and ERROR.** A timeout or 403 says nothing about the learner's work.
- **No spoilers** in the title, challenge, check titles or failure messages.
- **Prove the fault.** The last setup operation must establish the intended cause,
  not merely that something is broken.
- **Cost.** Every billable resource is in the pricing profile. Expensive profiles
  need `expensive: true` and are refused by default.
- **Cleanup.** Deleting the session group must remove everything. If a resource
  survives that, such as a soft-deleted vault or an assignment elsewhere, its
  removal must be designed and tested first.
- **Images** are pinned by digest, run as non-root and may be redistributed.

## From idea to `validated`

1. Write the challenge and the solution first.
2. Build one backend, then the other, and extend `test/contracts`.
3. Add outcome tests for the untouched state, the reference repair, an alternative
   repair and every shortcut you can think of.
4. Run `make check`. The status is now `experimental`.
5. Run live acceptance for both backends (see `CONTRIBUTING.md`) and compare the
   bill with the estimate. Only then change the status to `validated`.
