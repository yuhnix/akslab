# Assignment: the reception of camping De Zeewind

**From:** camping De Zeewind | **Approximate duration:** 60 minutes

> May my dog come along? Can I use a barbecue? Until what time can I stay? We answer this a
> hundred times a day, and it is all in our documents. We tried a chatbot once. It promised
> guests a swimming pool. We do not have one. Can you make one that only says what is true?

You build this in five steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on.

## What is there already

| ConfigMap | What is in it |
|---|---|
| `documents` | Five short documents of the camping site |
| `rag` | Four small programs: `index.py`, `assistant.py`, `exam.py`, and `azure.py`, which the others use |

The models need quota in your subscription, and may answer differently each time. The
programs send the documents of this lab and the questions to them. One run of the steps
costs less than a cent by our calculation.

## Before you start

The cluster already runs. Open a terminal, and set the names that all steps use:

```bash
eval "$(akslab context --shell)"
az account set --subscription "$SUBSCRIPTION_ID"
kubectl config set-context --current --namespace akslab-app
```

Do this again in every new terminal. Create nothing outside `$RESOURCE_GROUP`: only that
group is removed for you at the end.
