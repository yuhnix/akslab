# Hints

## Hint 1

`kubectl -n akslab-app logs deployment/mcp` shows every tool that was called. If the answer
says *forbidden*, Kubernetes also tells which permission is missing.

## Hint 2

`kubectl auth can-i --list -n akslab-app --as system:serviceaccount:akslab-app:mcp` shows
everything the server may do. That list should be short.

## Hint 3

A Job cannot be changed. To try again: `kubectl -n akslab-app delete job assistant`, and
apply it once more. If it cannot connect, compare its label with the one in the network
policy.
