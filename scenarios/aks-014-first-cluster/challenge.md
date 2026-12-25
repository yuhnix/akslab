# Assignment: a first cluster for Garden Centre Lindehof

**From:** Garden Centre Lindehof | **Approximate duration:** 75 minutes, of which 10 waiting

> Hello! We are opening a web shop and our developers deliver it as a container. They say
> we need "Kubernetes". We have an Azure subscription, but there is nothing in it at all.
> Could you build a cluster for us and show us that something runs on it? It does not
> have to be big. We do want it to be neat: no shared passwords, and not open to the
> whole world before we have seen it ourselves.

You build everything yourself, in six steps. Each step explains what you make and why,
has commands you can use, and is checked before you go on.

## What was agreed

| Subject | Agreement |
|---|---|
| Place | Everything in the empty resource group that is ready for you |
| Network | From the range 10.20.0.0/16; at least a /24 for nodes |
| Size | One node of the agreed size, and the free control plane |
| Sign-in | Only with personal accounts from Entra ID, with roles in Azure |
| Exposure | The Kubernetes API and the web shop only from your own address, for now |

## Before you start

Open a terminal, and set the names that all steps use:

```bash
eval "$(akslab context --shell)"
az account set --subscription "$SUBSCRIPTION_ID"
az resource list -g "$RESOURCE_GROUP" -o table     # prints nothing: it is really empty
```

Do this again in every new terminal. Use the names from these variables, because the
checks look for them. Create nothing outside `$RESOURCE_GROUP`: only that group is
removed for you at the end.

You may use the Azure Portal, Terraform or Bicep instead of the commands. Only the
result counts.
