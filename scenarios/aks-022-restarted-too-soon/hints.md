# Hints

## Hint 1

Read the events of the Pod: `kubectl -n akslab-app describe pod`. Who restarts the
container, and after how many seconds? Compare that with the time that the map needs.

## Hint 2

The Pod has two checks. One decides whether it gets traffic, the other whether it is
restarted. Write down the numbers of the second one and calculate how long the planner
gets before it is given up.

## Hint 3

You could make the numbers larger, but then a planner that hangs is noticed later as well.
Kubernetes has a third kind of check, meant for exactly this: as long as it has not
passed, the other two wait.
