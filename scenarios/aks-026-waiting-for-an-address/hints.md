# Hints

## Hint 1

`kubectl -n akslab-app describe service intranet` shows more than `<pending>`. Read the
newest event to the end. It says who asked for something, what, and where.

## Hint 2

A Service of this type is a request to Azure. The cluster carries it out with an identity
of its own, not with yours. `az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query
identity` shows which one.

## Hint 3

Look at what that identity may do now: `az role assignment list --all --assignee <principal
ID> -o table`. On which subnet does it have rights, and on which one does it need them?
