# Request: ready for the busiest day

**From:** the owner of the web shop | **Approximate duration:** 35 minutes

> Friday is our busiest day of the year. Last time we sat there all day adding servers by
> hand, always too late. Can the shop do that by itself? When it is quiet, two is enough
> for us. More than six we cannot afford. One more thing: customers come in waves. Last
> year everything was switched off in a quiet moment, and ten minutes later the next wave
> came. Please do not be too quick with that.

Nothing is broken. You decide how to build it.

## Requirements

- The number of replicas of `webshop` follows how busy it is, between 2 and 6.
- The target is an average CPU use of 60% of what each replica requests.
- Replicas are added as soon as they are needed. They only go away when the shop has been
  quiet for at least 10 minutes.
- The shop stays Ready.

## Done when

- Scaling of Deployment `webshop` in namespace `akslab-app` works as described, and it can
  measure how busy the shop is. The first measurements take a few minutes.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
