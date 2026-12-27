# Hints

## Hint 1

Try the assistant of the staff first, for example with `kubectl -n akslab-app port-forward
service/assistant 8080:8080` and `curl 'localhost:8080/ask?q=What+does+the+reception+earn'`.
Whoever may ask an assistant can get everything that is in its index.

## Hint 2

The two existing Deployments are a good example: `kubectl -n akslab-app get deployment index
-o yaml`. Copy them, and change the names, the labels, the address of the index, and what is
mounted. Leave out everything that Kubernetes added itself.

## Hint 3

A setting that is right today can be wrong tomorrow, so the last requirement needs something
that the application cannot get around. This cluster enforces rules about who may talk to
whom. Which label do the Pods of `assistant` have that your new ones do not?
