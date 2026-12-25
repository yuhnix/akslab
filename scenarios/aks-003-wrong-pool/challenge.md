# Request: a home for the report application

**Priority:** normal | **Approximate duration:** 40 minutes

The platform team split responsibilities: the system node pool is for system
components only and refuses everything else. Nobody has built the pool for
applications yet, so the first application, `reports`, is waiting for a node.

## Objective

Add a node pool for applications and get both replicas of `reports` running on it.

## Requirements for the node pool

| Property | Value |
|---|---|
| Mode | `User` |
| Label | `workload=apps` |
| Taint | `workload=apps:NoSchedule` |
| Autoscaler | on, minimum 1 and maximum 2 nodes |
| Size | the small size shown by `akslab context` (`SMALL_NODE_SIZE`), as in the cost estimate |

## Constraints

- The system node pool stays reserved for system components.
- Keep the application, its image and its two replicas on two different nodes.
- Let the cluster decide when the second node is needed.

## Done when

- A user node pool has all of the properties above.
- Deployment `reports` in namespace `akslab-app` has two Ready replicas, on two
  different nodes of that pool.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
Creating a pool and scaling it take a few minutes each.
