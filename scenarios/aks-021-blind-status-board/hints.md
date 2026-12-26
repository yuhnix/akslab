# Hints

## Hint 1

HTTP 403 is not 401. The cluster knows who is asking and says no. So first find out who
that is: under which account does the Pod run?

## Hint 2

You can ask the cluster yourself: `kubectl -n akslab-app auth can-i list pods
--as=system:serviceaccount:akslab-app:<account>`. Try it for the account of the board. Try
it for other accounts in the namespace as well.

## Hint 3

Access takes three things: a role that says *what*, an account that says *who*, and
something that connects the two. The first two are fine. Read the third one line by line.
