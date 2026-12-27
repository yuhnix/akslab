# Hints

## Hint 1

Quota is given per model and per region. `az cognitiveservices usage list -l "$LOCATION" -o
table` shows what you have. Try a lower capacity, or another small model.

## Hint 2

The log tells where it stopped: `kubectl -n akslab-app logs job/index`. An error of
`login.microsoftonline.com` is about the federated credential; 401 or 403 of your model is
about the role, which may need a few more minutes. Then delete the Job and apply it again.

## Hint 3

An exam with three out of four? `kubectl -n akslab-app logs job/exam` shows every answer. A
language model is not always the same; delete the Job and try once more. If it stays wrong,
look at which pieces were found, not at the model.
