# Assignment: a service mesh for Tea House De Linde

**From:** Tea House De Linde | **Approximate duration:** 60 minutes

> Our web shop asks a price service for its prices. The auditor wants all traffic between
> our services encrypted. The developers want to try the new price service on a few customers
> first. And I want to be sure that only the web shop can ask for prices. Our developers have no
> time to build all that. Can the platform do it?

You build this in five steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on.

## What runs already

| Application | What it does |
|---|---|
| `webshop` | Asks for a price every second, and writes the answer in its log |
| `prices-v1`, `prices-v2` | The old and new price service, both behind Service `prices` |
| `visitor` | Also asks for prices, although it has no business there |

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
