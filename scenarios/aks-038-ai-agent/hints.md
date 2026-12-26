# Hints

## Hint 1

Quota is given per model and per region. `az cognitiveservices usage list -l "$LOCATION" -o
table` shows what you have. Try another model, or a lower capacity.

## Hint 2

The log of the Job tells where it stopped: `kubectl -n akslab-app logs job/investigate`. An
error of `login.microsoftonline.com` is about the federated credential; 401 or 403 of your
model is about the role, which may need a few more minutes.

## Hint 3

Variables empty in the Pod? The label must be on the *Pod*, and the annotation on the
service account, before the Pod starts. Delete the Job and apply it again.
