# Hints

## Hint 1

AKS has an add-on that shows secrets of a key vault as files in a Pod. It is not switched on
in this cluster. Look for "Secrets Store CSI Driver" in the documentation of AKS.

## Hint 2

The add-on has to sign in somehow. Of the ways it offers, one works with the service
account of the application and without any password. For that the managed identity must
trust that account, and must have a role on the vault. Do both exactly for this
application.

## Hint 3

An object of the kind `SecretProviderClass` describes what to fetch and as whom. The volume
of the Deployment then refers to it by name. When the Pod does not start, `kubectl
describe pod` shows the answer of Azure, which says precisely what is missing.
