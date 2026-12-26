# Assignment: tools for the assistant of Travel Agency Zonzee

**From:** Travel Agency Zonzee | **Approximate duration:** 45 minutes

> Our developers use an AI assistant all day. It would help if it could see for itself how our
> web shop is doing in the cluster. But we have read enough stories: it must not be able to
> delete anything, or read passwords. Not because we asked it nicely, but because it cannot.

You build this in five steps. Each step explains what you make and why, has commands you can
use, and is checked before you go on. You need no AI subscription: a small test program plays
the assistant. If you have an assistant that supports MCP, you can connect it as well.

## What is there already

| Part | What it is |
|---|---|
| `webshop` | The application the assistant should be able to look at |
| ConfigMap `assistant` | A small MCP server, `server.py`, and a test client, `client.py` |
| Service account `mcp` | An account for the server, without any permission |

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
