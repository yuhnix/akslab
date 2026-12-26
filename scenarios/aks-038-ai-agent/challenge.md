# Assignment: an agent for the night shift of Hotel De Kade

**From:** Hotel De Kade | **Approximate duration:** 60 minutes

> Our web shop for hotel vouchers does not start, and our only technician is asleep. That happens more often.
> Could an AI look first, so that whoever gets up knows what is going on? It may look at
> everything about the shop, but it may not touch anything. And no keys lying around, please.

You build this in four steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on.

## What is there already

| Part | What it is |
|---|---|
| `webshop` | Does not start. Try not to look why: that is the work of the agent |
| `mcp` | An MCP server with tools that can only look. AKS-037 shows how to build it |
| `agent.py` in ConfigMap `assistant` | The agent: about 60 lines |

The web shop needs a setting `WELCOME_TEXT`. The hotel wants it to say `Welcome aboard`.

> [!NOTE]
> The model needs quota in your subscription, and may answer differently each time. The agent sends
> the names, events and logs of this lab to the model. It costs a few cents at most.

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
