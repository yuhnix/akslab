# Contributing

Open an issue before a large change. New scenarios start with
[scenario authoring](docs/scenario-authoring.md). Contributions are licensed under
Apache-2.0.

## Offline development

You need Go 1.26+, Terraform 1.17+, Bicep, golangci-lint 2 and, for the janitor,
PowerShell 7.4+.

```console
$ make -j4 check        # everything that needs no Azure
$ make test-azurite     # registry protocol; needs a container engine (DOCKER=podman)
$ make vuln
```

Tests skip when `bicep` or `pwsh` is missing locally and fail in CI. CI has no Azure
credentials. Keep it that way: pull requests must never cost money.

Rules that reviewers hold on to:

- Changes to one backend come with the same change to the other and to
  `test/contracts`.
- Code that deletes needs a test in which ownership does *not* match.
- `ERROR` (could not find out) and `FAIL` (found out, it is wrong) stay separate.
- Pin images by digest, actions by commit and providers by lock file. After a
  provider upgrade, run `terraform providers lock` for all supported platforms.

## Live acceptance

This **costs money** and needs an initialized AKSLab with a healthy expiry service.

```console
$ make build
$ AKSLAB_LIVE=yes scripts/live-acceptance.sh terraform aks-001
$ AKSLAB_LIVE=yes scripts/live-acceptance.sh bicep aks-001
```

Each run stores sanitized JSON evidence in `evidence/`. Read it before sharing: it
contains resource IDs. The same script runs in the protected `azure-integration`
workflow, which needs an environment of that name with required reviewers, the
variables `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID` and
`AKSLAB_CONFIG`, and a federated credential for that environment.

Not covered by the script, to be done by hand before a release:

- expiry: start a session, delete `~/.local/share/akslab/sessions`, wait past the
  lifetime and confirm that both resource groups disappear;
- interrupting `start` during the deployment, and `destroy` halfway;
- comparing the bill with the estimate, one or two days later;
- a clean Linux installation, and a Mac, that follow only the documentation.

## Release

Compiling is not a reason to release; live evidence is. Before a release:

- [ ] both backends passed live acceptance, including the manual cases above;
- [ ] an abandoned lab was removed by the expiry service alone;
- [ ] nothing outside the session was changed or deleted;
- [ ] observed cost and known limitations are documented;
- [ ] a new user completed the documented workflow on a clean Linux system and on a Mac.

Then set the scenario status to `validated`, update `CHANGELOG.md`, tag, and run
`make release VERSION=x.y.z`.
