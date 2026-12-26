# Hints

## Hint 1

`kubectl -n akslab-app get hpa` shows the current and the wanted use. One of the two is
not a number. `kubectl -n akslab-app describe hpa tickets` tells you why.

## Hint 2

The measurements themselves are fine: `kubectl -n akslab-app top pods` works. The target
is a percentage. A percentage of what?

## Hint 3

Look at the resource settings of the container. There are settings for memory. What
would the autoscaler need to turn "0.05 core in use" into a percentage?
