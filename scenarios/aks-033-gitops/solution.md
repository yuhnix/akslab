# What you built here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Part | Purpose |
|---|---|
| Extension `microsoft.flux` | Runs Flux and keeps it up to date |
| Flux configuration | Which repository and branch the cluster follows |
| Kustomization with `prune` | Which folder, and that things which left Git are removed |

## What a real environment still needs

- **Review before merge.** Whoever may merge, may deploy. Protect the branch.
- **Separate folders or repositories** per environment, with a promotion from test to production.
- **Secrets** do not belong in Git. AKS-004 and AKS-031 read them from a key vault.
- **Notifications**: let Flux report when it cannot apply something.
- **Fewer rights for people.** When Git deploys, nobody needs write access to the cluster.
