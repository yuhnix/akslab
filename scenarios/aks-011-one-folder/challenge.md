# Request: one folder for all documents

**From:** the document team | **Approximate duration:** 35 minutes

> Hi! Our document service runs fine on two replicas. There is one thing we would like
> to change. Each replica has its own folder now, so a document that arrives at one
> replica is invisible to the other, and after a restart it is gone. Can you give us
> one folder that both use? We may add replicas on other nodes later. A file share in
> Azure is what our auditors expect. And please make sure that nobody loses our
> documents by deleting something in Kubernetes.

Nothing is broken. You decide how to build it.

## Requirements

- Both replicas read and write the same folder, also when they run on different nodes.
- The folder is an Azure file share of at least 5 GiB. Standard storage is fast enough,
  and a premium share costs more.
- When the storage claim is deleted, the documents stay.
- The application keeps its image, command and mount path `/data`. You may change what
  is behind its volume `data`.
- The service still has two Ready replicas afterwards.

The current files are test data and do not have to be moved.

## Done when

- Volume `data` of Deployment `documents` in namespace `akslab-app` is on a file share
  as described above.
- `kubectl -n akslab-app logs deployment/documents` reports more than one document in
  the folder. Look at this yourself; `akslab check` judges the configuration.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
