# Hints

## Hint 1

A namespace by itself limits nothing. Three separate things are asked: a ceiling for
everybody together, a default for each container, and a rule about rights. Kubernetes has a
different answer to each of them.

## Hint 2

As soon as a namespace has a ceiling for CPU and memory, Kubernetes refuses Pods that do
not say what they need. So the first answer creates the problem that the second one solves.
`kubectl explain resourcequota.spec` and `kubectl explain limitrange.spec.limits` show the
fields.

## Hint 3

The rule about rights needs no extra object. Look at the labels of the namespace
`akslab-app`. For the defaults: a container needs both a value that is reserved and a value
that is enforced.
