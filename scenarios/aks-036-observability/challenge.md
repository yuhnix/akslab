# Assignment: a view of the orders of Bookshop Het Hoekje

**From:** Bookshop Het Hoekje | **Approximate duration:** 60 minutes, of which 15 waiting

> Last week orders failed for three hours, and we only knew because a customer called. We want
> to see how the cluster and our orders are doing, on one screen. And we want a warning before
> the customers notice. We do not want to maintain another server for it.

You build this in five steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on.

## What runs already

`orders` handles simulated orders. It counts them, and gives the numbers on `/metrics`:

| Number | Meaning |
|---|---|
| `shop_orders_total` | Orders received since the start |
| `shop_order_errors_total` | Orders that failed. About one in ten, so there is something to see |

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

Does your Azure CLI have the extension `aks-preview`? Microsoft asks to remove it for step three:
`az extension remove --name aks-preview`. You can add it again afterwards.
