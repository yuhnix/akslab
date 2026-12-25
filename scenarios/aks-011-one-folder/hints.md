# Hints

## Hint 1

Look at `kubectl -n akslab-app get deployment documents -o yaml`. What kind of volume is
`data`, and how long does such a volume live? Then compare the access modes that
Kubernetes knows. Which one fits several nodes writing at once, and which Azure
storage supports it?

## Hint 2

AKS ships storage classes for Azure Files: `kubectl get storageclass`. Look at the
columns `PROVISIONER` and `RECLAIMPOLICY`. What happens to the share when a claim of
such a class is deleted, and is that what the customer asked for?

## Hint 3

You can write a storage class of your own that differs from the built-in one in a
single field. Create a claim with it, and wait until it is bound. Then replace the
source of volume `data` in the Deployment. When you patch, the old source has to be
removed in the same step, because a volume has exactly one.
