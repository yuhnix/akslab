# Assignment: a closed network for the Flower Auction

**From:** the Flower Auction | **Approximate duration:** 50 minutes

> Everything in our cluster can reach everything, and the whole internet too. An intern
> discovered that anybody can empty our stock with one request. We want it closed. The web
> shop may read the stock and nothing else, and may reach our supplier. Everything else: no.

You build this in five steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on.

## What runs already

| Application | What it does |
|---|---|
| `webshop` | Asks for the stock and calls the supplier, every second. Ready only when both work |
| `stock` | Gives the stock on `GET /stock`, and forgets everything on `DELETE /stock` |
| `curious` | Does nothing, but could do anything |

`https://mcr.microsoft.com` plays the part of the supplier.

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
