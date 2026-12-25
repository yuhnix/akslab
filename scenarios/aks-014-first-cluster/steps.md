# Steps

## Lay the network

A cluster consists of virtual machines, called **nodes**, and these need a network. You
make a virtual network with one part of it, a **subnet**, for the nodes.

The customer reserved 10.20.0.0/16. For the nodes a /24 is plenty: 256 addresses, of
which Azure keeps five. That may look small for hundreds of containers, but in this
cluster only nodes get an address from the subnet. Containers get theirs from a
separate, internal range. That is called an *overlay*.

Two ranges must not overlap. AKS itself uses 10.0.0.0/16 for internal Services, unless you
choose something else, so 10.20.0.0/16 fits next to it.

**Done when** the subnet exists. A network costs nothing.

### Commands

```bash
az network vnet create -g "$RESOURCE_GROUP" -n "$VNET" \
  --address-prefixes 10.20.0.0/16 --subnet-name "$SUBNET" --subnet-prefixes 10.20.0.0/24
```

Have a look at the result:

```bash
az network vnet subnet list -g "$RESOURCE_GROUP" --vnet-name "$VNET" -o table
```

## Give the cluster an identity

The cluster will do things in Azure by itself, such as placing nodes in your subnet and
making a load balancer. For that it needs an account. A **managed identity** is an
account without a password: Azure keeps the secret, and nobody can leak it.

You make the identity yourself, before the cluster exists. That way you can give it
permission first, and exactly as much as it needs: the role *Network Contributor* on this
one network. Not on the resource group, and certainly not on the subscription.

A new permission can take a few minutes to work. If the check does not see it yet, wait
a moment and check again.

**Done when** the identity may use the network, and nothing more than that.

### Commands

```bash
az identity create -g "$RESOURCE_GROUP" -n "$IDENTITY"
```

```bash
principal=$(az identity show -g "$RESOURCE_GROUP" -n "$IDENTITY" --query principalId -o tsv)
network=$(az network vnet show -g "$RESOURCE_GROUP" -n "$VNET" --query id -o tsv)
az role assignment create --role "Network Contributor" --scope "$network" \
  --assignee-object-id "$principal" --assignee-principal-type ServicePrincipal
```

## Create the cluster

Now the cluster itself. It has two parts. Azure runs the **control plane**, the brain, and
in the free tier you pay nothing for it. You pay for the **nodes**, on which the
applications run. **From this step on the lab costs money.**

The command is long because the customer wants it neat. This is what the options do:

| Option | Meaning |
|---|---|
| `--tier free` | No charge for the control plane, and no guaranteed uptime |
| `--node-count`, `--node-vm-size` | One machine of the size you saw in the estimate |
| `--vnet-subnet-id` | Nodes go in your subnet |
| `--network-plugin-mode overlay` | Containers get addresses of their own |
| `--assign-identity` | The cluster uses the identity from the previous step |
| `--enable-aad`, `--enable-azure-rbac` | Sign in with Entra ID, permissions through Azure roles |
| `--disable-local-accounts` | No shared administrator password exists |
| `--api-server-authorized-ip-ranges` | Only your address reaches the Kubernetes API |
| `--node-resource-group` | The group in which AKS puts the machines |

The last one deserves attention. AKS creates a **second resource group** for nodes, disks
and load balancers. It manages that group: look, but do not change anything there.

Creating takes 5 to 10 minutes. You can already read the next step's explanation of roles
in the Azure documentation, or get a coffee.

**Done when** the cluster is ready and has all the agreed settings. If one is missing,
the check tells you which.

### Commands

```bash
subnet=$(az network vnet subnet show -g "$RESOURCE_GROUP" --vnet-name "$VNET" -n "$SUBNET" --query id -o tsv)
identity=$(az identity show -g "$RESOURCE_GROUP" -n "$IDENTITY" --query id -o tsv)

az aks create -g "$RESOURCE_GROUP" -n "$CLUSTER" \
  --node-resource-group "$NODE_RESOURCE_GROUP" \
  --kubernetes-version "$KUBERNETES_VERSION" --tier free \
  --node-count 1 --node-vm-size "$NODE_SIZE" --node-osdisk-type Managed --node-osdisk-size 64 \
  --vnet-subnet-id "$subnet" --network-plugin azure --network-plugin-mode overlay \
  --assign-identity "$identity" \
  --enable-aad --enable-azure-rbac --disable-local-accounts \
  --api-server-authorized-ip-ranges "$AUTHORIZED_IP_RANGES" \
  --no-ssh-key -o table
```

Afterwards, see which machines AKS made in its own group:

```bash
az resource list -g "$NODE_RESOURCE_GROUP" -o table
```

## Get access

You made the cluster, and still you are not allowed in. Making a cluster is a permission in
Azure, working *in* the cluster is another one. That is on purpose: the person who pays
the bill does not have to be able to read the data.

You need two things:

1. **A role.** *Azure Kubernetes Service RBAC Cluster Admin* on this cluster. Give it to
   yourself. In real life a colleague would get a smaller role, for one namespace.
2. **A kubeconfig.** A file that tells `kubectl` where the cluster is. It holds no
   password: `kubelogin` signs you in with your Azure login.

Your own `~/.kube/config` stays untouched, because `$KUBECONFIG` points to a file for this
lab only.

Do you see `Forbidden`? Then the role is not active yet. That can take five minutes.

**Done when** `kubectl get nodes` shows one node that is `Ready`.

### Commands

```bash
me=$(az ad signed-in-user show --query id -o tsv)
cluster=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query id -o tsv)
az role assignment create --role "Azure Kubernetes Service RBAC Cluster Admin" --scope "$cluster" \
  --assignee-object-id "$me" --assignee-principal-type User
```

```bash
az aks get-credentials -g "$RESOURCE_GROUP" -n "$CLUSTER" --file "$KUBECONFIG" --overwrite-existing
kubelogin convert-kubeconfig -l azurecli
kubectl get nodes
```

## Run the web shop

An empty cluster is of no use to the customer. You describe what should run, and Kubernetes
makes it so and keeps it so. The description has a few parts:

- a **Namespace**, a separate compartment, with a label that refuses unsafe containers;
- a **Deployment**: which image, and how many copies (*replicas*). With two copies the
  shop survives the loss of one;
- a **readiness probe**: a question that Kubernetes keeps asking, "are you ready?". Only
  copies that answer get visitors;
- **requests**: how much processor and memory a copy needs, so that Kubernetes can find
  a place for it.

The image has a digest (`@sha256:...`) instead of a name such as `latest`. So you always run
exactly the same version. The web shop itself is a sample page from Microsoft.

**Done when** both copies are Ready. Try something fun as well: delete a Pod with
`kubectl -n akslab-app delete pod <name>` and see what happens.

### Commands

```bash
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Namespace
metadata:
  name: akslab-app
  labels:
    pod-security.kubernetes.io/enforce: restricted
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: webshop
  namespace: akslab-app
spec:
  replicas: 2
  selector:
    matchLabels:
      app: webshop
  template:
    metadata:
      labels:
        app: webshop
    spec:
      securityContext:
        runAsNonRoot: true
        runAsUser: 1654
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: web
          image: mcr.microsoft.com/dotnet/samples@sha256:9628a62d214f693b20697c010ba90288a7b2ba0961ece490526e7a51d5a83877
          ports:
            - name: http
              containerPort: 8080
          readinessProbe:
            httpGet:
              path: /healthz
              port: http
          resources:
            requests:
              cpu: 50m
              memory: 96Mi
            limits:
              memory: 256Mi
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: [ALL]
EOF
```

```bash
kubectl -n akslab-app rollout status deployment/webshop
kubectl -n akslab-app get pods -o wide
```

## Put it online

The web shop runs, but only the cluster can reach it. A **Service** gives the two copies one
fixed address. With type `LoadBalancer`, the cluster asks Azure for a public address, and
Azure spreads visitors over the copies. This is where the cluster's identity does its work.

The customer wants to see it first, before the rest of the world. That is what
`loadBalancerSourceRanges` is for: Azure lets only these addresses through. Your own
address is in `$AUTHORIZED_IP_RANGES`. Is that variable empty? Then fill in your public
address yourself, followed by `/32`.

It takes a minute or so before the address appears under `EXTERNAL-IP`.

**Done when** the web shop has an address that only you can reach. Open it in your
browser: `http://`, not `https://`.

### Commands

```bash
kubectl apply -f - <<EOF
apiVersion: v1
kind: Service
metadata:
  name: webshop
  namespace: akslab-app
spec:
  type: LoadBalancer
  loadBalancerSourceRanges: [$AUTHORIZED_IP_RANGES]
  selector:
    app: webshop
  ports:
    - name: http
      port: 80
      targetPort: http
EOF
```

```bash
kubectl -n akslab-app get service webshop -w      # stop with Ctrl-C when the address is there
```
