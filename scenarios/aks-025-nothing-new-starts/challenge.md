# Incident: the web shop does not start

**Severity:** 1 | **Approximate duration:** 40 minutes

Last night the nodes were restarted for maintenance. Everything came back except `webshop`:
it has no Pods at all, and new ones do not appear.

What happened this month, according to the logbook:

- 3rd: trial of a security product started, which inspects every new Pod
- 12th: web shop updated, no problems
- 24th: trial ended, the product and its namespace `image-guard` removed
- 25th, at night: maintenance of the nodes

## Objective

Get the web shop running, and prevent the same thing at the next restart.

## Constraints

- Keep the application, its image and its two replicas unchanged.
- The security product does not come back.
- Do not move the application to another namespace.

## Done when

- `webshop` in namespace `akslab-app` has two Ready replicas.
- Nothing is left that would stop new Pods again.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
