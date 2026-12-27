# Hints

## Hint 1

`kubectl -n akslab-app describe pod` tells why a Pod does not start. The disk is made only
when the first Pod needs it, which takes a minute. A volume that stays Pending until then is
normal.

## Hint 2

A Job does not run again when you apply it again. Delete it first: `kubectl -n akslab-app
delete job train-v1`. A Pod refused by the namespace shows up in the events of the Job.

## Hint 3

The predictor stops at once when its version has no approval, or does not exist. `kubectl -n
akslab-app logs deployment/predictor` tells which of the two. `kubectl rollout undo` brings
the previous version back.
