# Incident: the ledger does not start

**Severity:** 2 | **Approximate duration:** 30 minutes

The ledger application was deployed to a new cluster with the storage definitions
of another environment. Its disk was created within a minute, but the Pod has been
waiting ever since. The node is healthy and almost empty.

## Objective

Get the ledger running with a persistent Azure disk, and make sure the next disk
does not end up in the same situation.

## Constraints

- Keep the application, its image and its mount path unchanged.
- The data must stay on an Azure managed disk through a persistent volume claim:
  4 GiB, `ReadWriteOnce`.
- Do not replace the volume with node-local or temporary storage.
- Do not add nodes and do not recreate the cluster.

The volume is empty: nothing is lost when you replace the claim.

## Done when

- The claim that Deployment `ledger` uses is bound to an Azure managed disk.
- Its storage class no longer decides on a location before the Pod is scheduled.
- `ledger` in namespace `akslab-app` is Ready.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
