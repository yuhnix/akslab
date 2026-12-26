# Hints

## Hint 1

There is no Pod, so there is no Pod to describe. Which object was supposed to create it?
Follow the chain from the Deployment down, and describe every object on the way.

## Hint 2

The message names an object in the namespace and three numbers. Look at that object with
`kubectl -n akslab-app describe`. What is already in use, and by whom?

## Hint 3

You may not make the budget larger, but you can look at what each replica claims. Compare
that claim with what the ticket says that the application really uses. Do the sum for
three replicas.
