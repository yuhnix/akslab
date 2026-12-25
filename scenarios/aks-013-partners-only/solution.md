# Solution: Partners Only

## Idea

The address and the Service get separate lives: you create the address, the Service only
uses it. Because the address is outside the node resource group, the identity of the
control plane needs permission there. The Service limits who may connect; AKS turns
that into rules of the network security group.

## Steps

```bash
az network public-ip create -g "$RESOURCE_GROUP" -n pip-price-feed \
  --sku Standard --allocation-method Static --version IPv4

principal=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query identity.principalId -o tsv)
group=$(az group show -n "$RESOURCE_GROUP" --query id -o tsv)
az role assignment create --role "Network Contributor" --scope "$group" \
  --assignee-object-id "$principal" --assignee-principal-type ServicePrincipal

kubectl apply -f - <<EOF
apiVersion: v1
kind: Service
metadata:
  name: price-feed-partner
  namespace: akslab-app
  annotations:
    service.beta.kubernetes.io/azure-load-balancer-resource-group: $RESOURCE_GROUP
    service.beta.kubernetes.io/azure-pip-name: pip-price-feed
spec:
  type: LoadBalancer
  loadBalancerSourceRanges:
    - 203.0.113.0/24
  selector:
    app.kubernetes.io/name: price-feed
  ports:
    - name: http
      port: 80
      targetPort: http
EOF
kubectl -n akslab-app get service price-feed-partner -w
```

The role assignment can take some minutes to apply; the cluster keeps trying. Changing
the existing Service `price-feed` instead of adding a second one works too, but two
Services keep internal and external use apart.

To test, add your own address as an extra `/32` range and run `curl http://<address>/`.

## Expected state

- A static Standard address in the resource group of the cluster, used by the Service.
- Source range 203.0.113.0/24, and at most some single addresses.
- The internal Service still works.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Let AKS create the address | It is deleted together with the Service |
| An address in the node resource group | AKS manages that group; it disappears with the cluster |
| No source ranges | The whole internet reads the prices |
| Contributor on the subscription | Far more than the cluster needs for one address |
| `spec.loadBalancerIP` | Deprecated; use the annotations |

Tell the partner that the feed is not encrypted yet, and the customer that an address
range is not a login: everyone in the partner's network can read the feed. The
address costs money for as long as it exists, also without a Service.
