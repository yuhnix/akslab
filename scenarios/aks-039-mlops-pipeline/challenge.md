# Assignment: how many scoops tomorrow?

**From:** ice cream shop De Noordpool | **Approximate duration:** 50 minutes

> We throw away ice cream on cold days and run out on hot ones. My nephew made a program on
> his laptop that predicts how much we sell. It works, but nobody knows with which figures
> he made it, and last month he "improved" it and it got worse. Can you make this into
> something we can rely on?

You build this in five steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on. You need no knowledge of statistics.

## What is there already

ConfigMap `pipeline` in namespace `akslab-app`, with three small programs and the sales
figures:

| File | What it is |
|---|---|
| `train.py`, `serve.py`, `model.py` | Makes a model, answers questions with it, and what both share |
| `spring.csv` | Sales of February to April |
| `year.csv` | Sales of a whole year |
| `new-station.csv` | The same year and a bit more, partly measured with a new weather station |
| `exam.csv` | Days that are used for judging only |

## Before you start

The cluster already runs. Open a terminal, and set the names that all steps use:

```bash
eval "$(akslab context --shell)"
az account set --subscription "$SUBSCRIPTION_ID"
kubectl config set-context --current --namespace akslab-app
```

Do this again in every new terminal. Create nothing outside `$RESOURCE_GROUP`: only that
group is removed for you at the end.
