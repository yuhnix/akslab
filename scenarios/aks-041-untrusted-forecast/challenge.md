# Incident: the forecast is nonsense

**Severity:** 2 | **Approximate duration:** 30 minutes

A chain of ice cream parlours orders its ingredients by a forecast. The service `predictor`
calculates it with a model. `forecast-check` compares the forecast with the real sales of
the week, and since Monday it is not ready.

The parlours ran out of ice cream on Tuesday. The team of the predictor sees nothing wrong:
all Pods are Ready, there are no errors, and the answers come fast. "And last Monday we even
installed a better model."

## Objective

Give the parlours a forecast that they can use again.

## Constraints

- Keep `forecast-check`, its image, its command and its limit unchanged. The sales in it are
  real.
- Do not change the models in ConfigMap `models`. Training a new one takes a week.
- Keep `predictor` running.

## Done when

- `forecast-check` in namespace `akslab-app` is Ready.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal. Run
`akslab context` for resource names and the session kubeconfig, and `akslab check` to
validate.
