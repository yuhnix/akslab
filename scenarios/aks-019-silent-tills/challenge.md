# Incident: the tills do not know the stock

**Severity:** 2 | **Approximate duration:** 30 minutes

The security team closed the namespace: from now on, applications can only be reached
when a rule allows it. For the tills there is such a rule. Even so, `tills` cannot reach
the application `stock` any more, and sells things that are not there.

## Objective

Let the tills reach the stock service, and nobody else.

## Constraints

- The namespace stays closed by default. Leave the rule `default-deny` as it is.
- Only the Pods of `tills` may reach `stock`. Other applications, in this namespace or
  another, may not.
- Keep both applications unchanged.

## Done when

- `tills` in namespace `akslab-app` is Ready.
- No other application can reach `stock`.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
