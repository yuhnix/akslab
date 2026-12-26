# Steps

## Install Flux

With **GitOps** a program inside the cluster reads a Git repository and makes the cluster
equal to it, again and again. Nobody pushes to the cluster, so nobody needs a password for it.
The history of Git tells who changed what, and undoing a change is one `git revert`.

**Flux** is such a program. You can install it yourself, but Azure also offers it as a cluster
extension: Azure then installs and updates it, and shows its state in the portal. Argo CD is
the well-known alternative, and is available as an extension too.

The two `az extension add` commands add commands to your Azure CLI. They change nothing in
Azure. The third command takes about five minutes.

**Done when** the extension is installed.

### Commands

```bash
az extension add --upgrade --name k8s-extension
az extension add --upgrade --name k8s-configuration
```

```bash
az k8s-extension create -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER" --cluster-type managedClusters \
  --name flux --extension-type microsoft.flux
```

Look at what runs now:

```bash
kubectl -n flux-system get pods
```

## Connect the repository

Now tell Flux where to look. A **Flux configuration** names a repository, a branch, and one or
more *kustomizations*: folders with manifests, each with its own settings.

The example has two folders. `v1` is what should run today: a web shop with two replicas and
a separate Christmas banner. Have a look at the files in the repository before you connect it:
`scenarios/aks-033-gitops/gitops`. Do you want to make your own commits later? Fork the
repository on GitHub and use the address of your fork.

Flux gets no password, because the repository is public. For a private one you would give it
a key that can only read.

**Done when** Azure reports that the cluster is *Compliant*: everything in the folder exists
and is healthy.

### Commands

```bash
GIT_REPO=https://github.com/yuhnix/akslab      # or your fork
az k8s-configuration flux create -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER" --cluster-type managedClusters \
  --name webshop --namespace flux-config --scope cluster --url "$GIT_REPO" --branch main --sync-interval 1m \
  --kustomization name=app path=./scenarios/aks-033-gitops/gitops/v1 prune=true sync_interval=1m
```

## Watch Git win

Nobody typed `kubectl apply`, and still the web shop runs. The label that Flux puts on
everything it makes shows where it came from.

Now do what the developers did: change something by hand. Delete the web shop, or scale it to
five. Within about a minute Flux sees the difference and restores what Git says. That is the
heart of GitOps: a change that is not in Git does not last. It also means that you no longer
repair a cluster by hand at night, because Flux undoes the repair. `az k8s-configuration flux
update --suspend true` exists for emergencies.

**Done when** the web shop runs with at least two replicas, made by Flux.

### Commands

```bash
kubectl -n akslab-app get deployments --show-labels
kubectl -n akslab-app delete deployment webshop
kubectl -n akslab-app get deployments --watch      # stop with Ctrl-C when it is back
```

## Ship version two

Version two needs three replicas, and Christmas is over, so the banner has to go. With a
repository of your own you change the files in a commit, and Flux does the rest. Folder `v2` of
the example is that commit, already made. By pointing the kustomization at it you do what a
merge would do.

Pay attention to the banner. Nothing in Git says "delete the banner"; it is just not there any
more. Flux removes it because of `prune=true`. Without that setting it leaves things
behind, and nobody knows that they still run.

With your own fork: change `replicas` to 3 in `v1/webshop.yaml`, remove `banner.yaml` and its
line in `v1/kustomization.yaml`, commit and push. That is the better exercise.

**Done when** the web shop has three replicas and the banner is gone.

### Commands

```bash
az k8s-configuration flux kustomization update -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER" --cluster-type managedClusters \
  --name webshop --kustomization-name app --path ./scenarios/aks-033-gitops/gitops/v2 --prune true
```

```bash
kubectl -n akslab-app get deployments --watch      # stop with Ctrl-C
```
