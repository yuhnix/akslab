# Incident: invoices without orders

**Severity:** 2 | **Approximate duration:** 40 minutes

The application `invoices` reads order data from a virtual machine in the same virtual
network. Last weekend the cluster was replaced by a new one in a new subnet. Its old
range, `10.20.100.0/24`, now belongs to another department. Since the move, `invoices`
gets no answer.

The machine itself is fine: it serves the data on port 8080.

## Objective

Let the new cluster reach the order data.

## Constraints

- Only the cluster's nodes may reach the machine, and only on port 8080. The other
  department and the rest of the network may not.
- The data subnet stays protected by its network security group.
- Keep the application unchanged. You cannot sign in to the machine, and do not need to.

## Done when

- `invoices` in namespace `akslab-app` is Ready.
- Nothing else has access to the machine.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
