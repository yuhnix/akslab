# Incident: two of three ticket shops

**Severity:** 3 | **Approximate duration:** 20 minutes

The ticket shop `tickets` has to run three times, because a large concert goes on sale
tomorrow. Two copies are running. The third one is nowhere: `kubectl get pods` does not
show it, not even as waiting. The node has plenty of room.

## Objective

Get all three replicas running.

## Constraints

- Keep the application and its image unchanged, and keep three replicas.
- The platform team decides how much each team may use. Their settings in the namespace
  stay as they are.
- The application is quiet: it uses about 0.05 CPU core per replica, and 0.2 at its
  busiest moment so far.

## Done when

- Deployment `tickets` in namespace `akslab-app` has three Ready replicas.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
