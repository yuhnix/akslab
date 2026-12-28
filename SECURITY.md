# Security

Report vulnerabilities privately through **Security → Report a vulnerability** on
the GitHub repository, not in a public issue. Reports about deleting or reaching
anything outside a session have the highest priority. Until 1.0 only the latest
release is supported.

## Trust boundary

- AKSLab acts as *your* Azure CLI identity. It has no server and no telemetry.
- Scenarios, infrastructure code and the janitor runbook are embedded in the binary.
  AKSLab does not load scenarios from elsewhere.
- The learner owns the subscription, so validation is feedback, not proof for an exam.

## What is stored

| Where | What | Credentials |
|---|---|---|
| `~/.config/akslab/config.yaml` | subscription, limits, expiry service IDs | none |
| `~/.local/share/akslab/` (mode 0700) | sessions, reports, IaC state, kubeconfig | none; the kubeconfig calls `kubelogin` |
| Table `akslabsessions` in your subscription | session registry | none; Entra access only |

On a Mac, both directories are `~/Library/Application Support/akslab/`.

The ownership nonce in these files is an identifier against mistakes, not a secret
that protects against somebody who already has write access to your subscription.

## Known exposure

A lab cluster has a public API endpoint. It accepts Entra identities only, and
`--authorized-ip` limits it to your address. The learner is cluster administrator
of the disposable cluster. The container registry has a public endpoint because the
Basic tier has no alternative; anonymous access and the admin user are off.
