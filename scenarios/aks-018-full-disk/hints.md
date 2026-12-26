# Hints

## Hint 1

Look at the disk from the inside: `kubectl -n akslab-app exec deployment/orders -- ls -lh
/data`. Then find out which Kubernetes object asked for this disk, and for how much.

## Hint 2

A disk in Azure can grow while it is in use, and Kubernetes can ask for it. Look at the
storage class of the claim. Which of its fields says that growing is allowed?

## Hint 3

You do not have to touch the disk in Azure or the Pod. One number in one object is enough.
Afterwards, watch the events of that object: growing happens in two steps, first the disk
and then the file system on it.
