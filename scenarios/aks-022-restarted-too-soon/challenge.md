# Incident: the route planner keeps restarting

**Severity:** 2 | **Approximate duration:** 30 minutes

The application `route-planner` loads a road map when it starts. With the new map of the
whole of Europe that takes about a minute. Since then the planner has not finished
starting once.

Last year the planner sometimes hung without anybody noticing. Since then Kubernetes
checks whether it is alive, and restarts it when it is not.

## Objective

Get the route planner running.

## Constraints

- Keep the application, its image and its command unchanged. The map cannot load faster.
- A planner that hangs must still be restarted within a minute.

## Done when

- `route-planner` in namespace `akslab-app` is Ready and stays Ready.
- The check for a hanging planner still works.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
