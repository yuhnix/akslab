# Solution: Confidently Wrong

## Root cause

A search by meaning compares lists of numbers. An *embedding model* makes such a list from a
text. That works only when the question and the documents went through the **same** model.

| Service | Setting | Since |
|---|---|---|
| `assistant` | `EMBEDDING=sentences-2026` | last week |
| `index` | `EMBEDDING=sentences-2024` | always |

Every model has its own meaning for the first number, the second number, and so on. Between
two models the comparison gives noise. The scores in the log of `exam` show it: far too low,
or high for the wrong document. The index still returns the "closest" one, because there is
always a closest one.

No error appears, because both models give lists of the same length. With another length the
index would have refused.

## Repair

Bring the index to the new model. It makes its lists at the start, so it has to start again:

```bash
kubectl -n akslab-app patch configmap index-settings --type merge -p '{"data":{"EMBEDDING":"sentences-2026"}}'
kubectl -n akslab-app rollout restart deployment/index
kubectl -n akslab-app rollout status deployment/index --timeout=120s
```

Taking the assistant back to `sentences-2024` works as well. It is the faster way in a real
incident with millions of documents, where building the index again takes hours. The
improvement is then postponed.

## Expected state

- Both services use the same embedding model.
- `exam` is Ready: all questions lead to the right document.

## Why not the alternatives?

| Shortcut | Problem |
|---|---|
| Add words to the documents until the exam passes | Repairs four questions, and no others |
| Another language model | It would write better sentences about the wrong document |
| Return more documents | The right one is there by accident or not at all |
| Only restart the services | They read the same settings again |

## How to prevent it

- Store the name of the embedding model *in* the index, and refuse to search with another
  one. AKS-040 does this.
- Build a new index next to the old one, give it an exam, and then move the assistant to it.
- Alarm on low scores. A sudden drop is the only trace that this fault leaves.
