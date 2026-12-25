# Incident: the front end does not scale out

**Severity:** 3 | **Approximate duration:** 50 minutes

The web front end was scaled to 24 replicas for a campaign. Part of the Pods stay
Pending. CPU and memory are nearly idle, and a colleague who tried to add a node to
the existing pool got an error about the network.

## Objective

Get all 24 replicas running, and leave the cluster in a state in which it can grow by
at least one more node.

## Constraints

- Keep the application, its image and its 24 replicas unchanged.
- Stay in the existing virtual network (`10.20.0.0/16`) and cluster.
- Use the small node size shown by `akslab context` (`SMALL_NODE_SIZE`), and at most
  two extra nodes, as in the cost estimate.

## Done when

- Deployment `web-frontend` in namespace `akslab-app` has 24 Ready replicas.
- A node pool that runs the application has enough free addresses for another node.
- The cluster and all node pools are healthy.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
