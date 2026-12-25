# Hints

## Hint 1

The application says what is wrong: look at the readiness messages in
`kubectl describe pod`, or at its log. There is an Entra ID error code in there; look
up what it means. You are looking at a sign-in problem, not yet a vault problem.

## Hint 2

Entra ID accepts a service account token only when issuer, subject and audience all
match a federated credential on the managed identity. List those credentials with
`az identity federated-credential list` and compare the subject with where the
application lives now.

## Hint 3

Once the sign-in works the message changes. Authentication is who you are,
authorization is what you may do: check which Azure roles the managed identity has on
the vault, and find the built-in role that reads secret contents and nothing else.
