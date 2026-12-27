# Hints

## Hint 1

Look at how `predictor` is made: `kubectl -n akslab-app get deployment predictor -o yaml`.
Your training needs the same image, the same disk and the same security settings, and one
volume more.

## Hint 2

Kubernetes has a kind of object that starts work on a schedule. Three of its fields decide
about the wishes of the stall: when, according to which clock, and what to do when the
previous run is still busy.

## Hint 3

The program cannot write to the disk? A disk belongs to a group. The Pod of `predictor`
shows which user and group it uses, in `securityContext`. `kubectl create job --from=...`
starts planned work right now.
