# Incident: nobody can manage the new cluster

**Severity:** 2 | **Approximate duration:** 50 minutes

A new cluster was delivered with a private API server. Operators work from a
management VM in a network of its own, which is peered with the network of the
cluster. From that VM `kubectl` cannot find the API server. The cluster itself is
healthy, and the network team confirms that the peering is connected.

## Objective

Make the API server reachable from the management VM, by its normal name.

## Constraints

- The API server stays private: no public endpoint, no public DNS name.
- Do not turn on `az aks command invoke`: it bypasses the private path.
- Fix it for the management network, not for one machine: no entries in `/etc/hosts`.
- Do not move the VM and do not recreate the cluster.

## Working in this lab

Your own computer has no path to the API server either, so `kubectl` does not work
from there. That is intended. Everything you need goes through Azure. You can run a
command on the VM without signing in to it:

```bash
az vm run-command invoke -g "$RESOURCE_GROUP" -n "$MANAGEMENT_VM" \
  --command-id RunShellScript --scripts "hostname -I" --query 'value[0].message' -o tsv
```

## Done when

- The management VM resolves the API server's name to its private address and gets an
  answer from it. An answer that asks you to sign in is fine.
- Every machine in the management network can do the same.
- The API server is still private.

Run `akslab context` for resource names and `akslab check` to validate.
