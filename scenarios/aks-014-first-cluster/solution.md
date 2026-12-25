# What you build here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Part | Made in step | Purpose |
|---|---|---|
| Virtual network and subnet | Lay the network | Place for the nodes |
| Managed identity with one role | Give the cluster an identity | The cluster acts in Azure without a password |
| AKS cluster, one node | Create the cluster | Runs the applications |
| Node resource group | Create the cluster, by AKS | Machines, disks, load balancer |
| Role on the cluster | Get access | Lets you work in it |
| Namespace, Deployment | Run the web shop | Two copies of the shop |
| Service, public address | Put it online | One way in, for you only |

A visitor takes this route: public address, load balancer, node, Service, one of the Pods.

## What a real web shop still needs

- **More than one node**, preferably in several availability zones. Now everything stops
  when this one machine stops.
- **A paid control plane tier**, which has an uptime guarantee.
- **HTTPS and a name**, with an ingress or gateway in front of the application.
- **Updates**: channels and a maintenance window. AKS-012 practises that.
- **Monitoring**, backups and a budget alert.
- **Infrastructure as code**. You typed the commands once to understand them. For a real
  customer you write them down in Terraform or Bicep, so that a second cluster is the same.

## Go on

- AKS-003 adds a node pool for applications.
- AKS-006 gives a pipeline access to one namespace.
- AKS-013 opens an application to one partner on a fixed address.
