# Incident: the monthly report never finishes

**Severity:** 2 | **Approximate duration:** 20 minutes

The application `month-report` loads the figures of the month and makes a report. It
worked for years. This month there are more customers than ever, and the application
starts, begins to load, disappears and starts again. The last line in its log is always
the same, and it is not an error.

## Objective

Get the report ready.

## Constraints

- Keep the application, its image and its command unchanged.
- The application shares its node with others, so it must stay limited in what it can
  use: at most 512 MiB of memory.
- Do not add nodes.

## Done when

- `month-report` in namespace `akslab-app` is Ready and stays Ready.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
