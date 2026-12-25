# Hints

## Hint 1

If the check does not find something that you did create, compare names. Run
`az resource list -g "$RESOURCE_GROUP" -o table` and `akslab context`. In a new terminal the
variables are empty until you run `eval "$(akslab context --shell)"` again.

## Hint 2

`Forbidden` or `AuthorizationFailed` right after you gave a permission usually means:
wait. Azure needs up to five minutes, sometimes ten. If it lasts, check on whom and on
what the role was given with `az role assignment list --scope <id> -o table`.

## Hint 3

Did a cluster setting go wrong? The check says whether you can still change it. If not,
`az aks delete -g "$RESOURCE_GROUP" -n "$CLUSTER"` removes only the cluster. Network and identity
stay, so you repeat one step and not all of them. For an application that does not start,
read the last lines of `kubectl -n akslab-app describe pod`.
