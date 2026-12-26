# Hints

## Hint 1

Flux writes down what it is doing. `kubectl get gitrepositories,kustomizations -A` shows
whether it could read the repository and whether it could apply the folder.

## Hint 2

`az k8s-configuration flux show -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER"
--cluster-type managedClusters --name webshop` gives the state per object under `statuses`.
A path that does not exist is the most common mistake; it starts with `./` and is counted
from the top of the repository.

## Hint 3

Does the banner stay? Then `prune` was off when version one was applied. Set it on the
kustomization; Flux keeps a list of what it made and cleans up at the next round.
