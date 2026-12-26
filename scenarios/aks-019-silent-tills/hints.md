# Hints

## Hint 1

`kubectl -n akslab-app describe pod -l app.kubernetes.io/name=tills` shows how the call
fails. A connection that is refused fails at once. What does it mean when there is only
silence?

## Hint 2

Read the rules as the cluster understands them: `kubectl -n akslab-app describe
networkpolicy`. For the one about the tills, ask two questions: *who* does it let
through, and *where to*? Compare both answers with the real Pods.

## Hint 3

There is more than one thing wrong with the rule. Check the labels of the calling Pods
with `--show-labels`. Then follow the call through the Service: at which port does the
traffic arrive at the Pod? A network policy looks at Pods, not at Services.
