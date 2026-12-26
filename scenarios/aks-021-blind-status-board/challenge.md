# Incident: the status board sees nothing

**Severity:** 3 | **Approximate duration:** 30 minutes

The application `status-board` shows on a screen which applications run in the namespace.
For that it asks the Kubernetes API for the list of Pods. The cluster refuses. The team
that made the board says: "The role is there, we checked."

## Objective

Let the board read the list of Pods in its own namespace.

## Constraints

- The board may read Pods in `akslab-app` and nothing else: no other namespaces, no
  secrets or settings, and no changes.
- Keep the application, its image and its service account unchanged.

## Done when

- `status-board` in namespace `akslab-app` is Ready.
- It has no more access than it needs.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
