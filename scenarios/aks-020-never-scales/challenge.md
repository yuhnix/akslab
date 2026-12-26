# Incident: busy, and nothing happened

**Severity:** 2 | **Approximate duration:** 30 minutes

The ticket shop `tickets` runs twice. When it is busy, the cluster should add copies by
itself, up to five. During the last sale the two copies were overloaded for an hour and
no third one came. There were no alarms. The shop works at the moment, because it is
quiet.

## Objective

Make sure that automatic scaling works before the next sale.

## Constraints

- The agreement stays the same: two to five replicas, at 70% average CPU use.
- Keep the application and its image unchanged.
- Setting a higher number of replicas by hand is not a solution.

## Done when

- The autoscaler of `tickets` in namespace `akslab-app` can calculate how many replicas
  are needed.
- The application is still Ready.

After a change it takes a few minutes before the first measurements arrive.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
