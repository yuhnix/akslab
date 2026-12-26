# Request: a copy to practice on

**From:** the product team | **Approximate duration:** 40 minutes

> We want to clean up our product catalog, and we would like to practice first. Can you
> put a copy next to it, with the same data as the real one? When we break it, nothing may
> happen to the real catalog. And please keep the moment that you copied, so that we can
> start again from there. Oh, and the catalog cannot be switched off for this.

Nothing is broken. You decide how to build it.

## Requirements

- A second Deployment `catalog-test` in namespace `akslab-app`, with the same image and
  command as `catalog`.
- It works on a disk of its own, which starts with the data of the original disk at one
  moment. Use the snapshots that Kubernetes and Azure disks offer for this.
- That snapshot is still there afterwards.
- The original catalog keeps running, on its own disk.

## Done when

- `catalog-test` is Ready and reports the same line as `catalog`. Look at this yourself
  with `kubectl logs`; `akslab check` judges the configuration.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
