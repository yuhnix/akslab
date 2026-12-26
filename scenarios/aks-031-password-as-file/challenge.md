# Request: the password as a file

**From:** the makers of the web shop | **Approximate duration:** 50 minutes

> Our shop runs in demo mode at the moment, because it does not have the password of the
> database yet. The password is in your key vault. Our software is a bit old: it can only
> read a password from a file, `/secrets/shop-db-password`. It cannot sign in to Azure.
> Your security officer told us that the password may not be anywhere else than in the
> vault, so also not in a Kubernetes Secret. Can that be done?

Nothing is broken. You decide how to build it.

## Requirements

- The folder `/secrets` of Deployment `webshop` shows the secret `shop-db-password` from
  the key vault as a file with that name. It is the volume `secrets`, now an empty folder.
- The cluster fetches it with the managed identity that is ready for this. Only the
  service account `webshop` may use that identity.
- The identity can read secrets in this vault and nothing more.
- There is no copy in a Kubernetes Secret, and no other password to get this one.
- The application keeps its image, command and mount path.

## Done when

- `kubectl -n akslab-app logs deployment/webshop` reports that the password file was found.
  Look at this yourself; `akslab check` judges the configuration.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
