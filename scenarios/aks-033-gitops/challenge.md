# Assignment: Git is the boss for Bulb Grower Van Loon

**From:** Bulb Grower Van Loon | **Approximate duration:** 45 minutes

> Our developers deploy from their laptops. Last week nobody could say which version was
> running, or who had changed it. We want one place that describes what should run, and a
> cluster that keeps to it. We heard that this is called GitOps.

You build this in four steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on.

## What was agreed

| Subject | Agreement |
|---|---|
| Tool | Flux, as the extension that Azure maintains |
| Repository | Public: the example in the AKSLab repository, or your own fork |
| Deployment | Nobody uses `kubectl apply` for the web shop, only Git |

## Before you start

The cluster and the applications already run. Open a terminal, and set the names that all
steps use:

```bash
eval "$(akslab context --shell)"
az account set --subscription "$SUBSCRIPTION_ID"
kubectl get pods
```

Do this again in every new terminal. Create nothing outside `$RESOURCE_GROUP`: only that
group is removed for you at the end.
