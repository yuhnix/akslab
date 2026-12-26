# Incident: the database has no address

**Severity:** 1 | **Approximate duration:** 45 minutes

The application `customer-portal` looks up its database by name:
`customers.data.akslab.internal`. The name is in a private DNS zone in Azure, with address
`10.20.8.10`. Until last month a DNS server of the data team answered for these names.
That server has been switched off, as planned, because the zone in Azure replaces it.

Virtual machines in the same network find the database. The portal does not.

## Objective

Make the name work inside the cluster.

## Constraints

- Keep the application unchanged. It must use the name, not a fixed address.
- Another team also has DNS settings in this cluster, for `partner.example`. Leave those
  exactly as they are.
- The private DNS zone and its link to the network stay.

The database itself is not part of this exercise: the portal only looks up its address.

## Done when

- `customer-portal` in namespace `akslab-app` is Ready.
- The settings for `partner.example` are unchanged.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
