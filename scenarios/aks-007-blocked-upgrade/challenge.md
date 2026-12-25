# Change: upgrade the shop cluster

**Priority:** normal | **Approximate duration:** 75 minutes, mostly waiting

The shop cluster runs one Kubernetes minor version behind and has to follow. On
another cluster with the same setup the upgrade stopped halfway: a node could not be
emptied. This time you prepare it.

## Objective

Upgrade the control plane and all nodes by one minor version, while the shop keeps
at least one replica running.

## Constraints

- One minor version, along the upgrade path that AKS offers.
- Do not force the upgrade past the protection of the workload.
- Keep a disruption budget for the shop that guarantees at least one replica.
- Keep the application and its image unchanged. Extra replicas are allowed.
- Do not recreate the cluster, its node pool or the application.

## Done when

- Control plane and node pools run the next minor version and are healthy.
- The shop has a disruption budget that protects it and still lets Pods move.
- Deployment `storefront` in namespace `akslab-app` is Ready.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
A smooth upgrade takes 15 to 25 minutes. The Kubernetes API can be briefly
unavailable during that time. `akslab check` sees the result, not whether the shop
stayed up: watch that yourself with `kubectl -n akslab-app get pods -w`.
