# Hints

## Hint 1

`kubectl autoscale` creates the object that you need, but it cannot express every wish of
the customer. Create it that way if you like and look at what is missing, or write it as
YAML.

## Hint 2

A percentage needs something to be a percentage of. Check that the containers of the shop
say how much CPU they need, before you wonder why nothing is measured.

## Hint 3

`kubectl explain hpa.spec.behavior` shows that growing and shrinking are set separately.
Look for the setting that makes the cluster look back over a period before it decides. In
which of the two directions does the customer want that?
