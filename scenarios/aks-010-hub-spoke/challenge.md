# Request: connect the order portal to its data

**Priority:** high | **Approximate duration:** 90 minutes

The platform has a hub network with a firewall. The cluster lives in one spoke; a
second spoke with the order data has been delivered and still stands alone. The order
portal in the cluster needs `http://orders.data.akslab.internal:8080/`.

```text
  vnet-aks 10.20.0.0/16        vnet-hub 10.30.0.0/16        vnet-data 10.40.0.0/16
  +--------------------+       +------------------+         +--------------------+
  | snet-nodes         |<=====>|  Azure Firewall  |  . . .  | snet-data          |
  | 10.20.0.0/24       |  peer |                  |    ?    | 10.40.0.0/24       |
  +--------------------+       +------------------+         +--------------------+
```

Already present: the peering between cluster and hub, a route for `10.40.0.0/16` from
the cluster to the firewall, an empty route table on `snet-data`, and a private DNS
zone `data.akslab.internal` with the record of the data service.

## Objective

Connect the data network so that the order portal works, with all traffic between the
spokes crossing the firewall.

## Constraints

- The spokes are not connected to each other directly.
- The firewall sees both directions of the conversation.
- Open one thing: TCP port 8080 from the subnet of the cluster (`10.20.0.0/24`) to the
  data service (its address, or `10.40.0.0/24`).
- Use the existing private DNS zone. No fixed addresses or host entries in the cluster.
- Keep the application, its image and the data VM unchanged.

## Done when

- Deployment `order-portal` in namespace `akslab-app` is Ready.
- Hub and data network are peered in both directions, and routes lead through the
  firewall in both directions.
- The firewall contains no wide rule.
- The private DNS zone answers in the network of the cluster.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
Azure Firewall costs money every hour it exists, also when you are not working.
Destroy the session as soon as you are done.
