# Hints

## Hint 1

Kubernetes has one kind of object for work that ends, and another that starts such work on
a schedule. You need the second one. `kubectl explain` describes its fields.

## Hint 2

Three fields decide about the wishes of the hotel: when, according to which clock, and what
to do when the previous run is still busy. Without the second one the cluster uses UTC.

## Hint 3

`kubectl create job --from=...` starts a planned job right now. When no Pod appears,
describe the job: the namespace refuses Pods that do not state that they run without root
and without extra rights. The Deployment `bookings` shows which settings are needed.
