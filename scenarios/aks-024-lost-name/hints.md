# Hints

## Hint 1

Azure gives the right answer, as the machines in the network show. A Pod does not ask Azure
directly. Look at `/etc/resolv.conf` in the Pod: who does it ask?

## Hint 2

The DNS service of the cluster runs in namespace `kube-system`. Look at its log:
`kubectl -n kube-system logs -l k8s-app=kube-dns`. To which address does it send the
question for this name?

## Hint 3

AKS manages the main settings of its DNS service, and has one separate place for the
customer's own additions. Find that place in `kube-system`. And remember that a program
does not always notice that its settings have changed.
