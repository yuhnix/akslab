# Request: something that happens every night

**From:** the hotel | **Approximate duration:** 30 minutes

> Hello! Every night somebody at the desk opens a page of our booking system, so that it
> prepares the overview for the next day. Of course that is forgotten sometimes. Can the
> system do it by itself, at two o'clock at night? Our time, please, in summer and in
> winter. And if one night it takes very long, do not start a second one next to it. That
> went wrong before.

Nothing is broken. You decide how to build it.

## Requirements

- Every night at 02:00, Amsterdam time, something calls `http://bookings/healthz`. That
  is the page that prepares the overview.
- It is called `nightly-overview` and runs inside the cluster, in namespace `akslab-app`.
- A new run never starts while the previous one is still busy.
- Prove that it works: it has run successfully once. You do not have to wait until night.
- The booking site keeps running.

The namespace enforces strict security settings for every Pod. The image
`mcr.microsoft.com/azurelinux/base/core:3.0` contains `curl` and can run without root.

## Done when

- `nightly-overview` is planned as described and has succeeded once.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
