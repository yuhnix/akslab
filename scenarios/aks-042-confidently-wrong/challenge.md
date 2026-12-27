# Incident: the assistant answers another question

**Severity:** 2 | **Approximate duration:** 35 minutes

Guests of camping De Zeewind can ask questions to an assistant. It looks up the document
that belongs to the question, and quotes it. In the background there are two services:

| Deployment | What it does |
|---|---|
| `assistant` | Receives the question and asks the index which document is closest |
| `index` | Keeps the documents, and finds the closest ones |

Last week a colleague improved the assistant. Since then, guests who ask about their dog
read about barbecues. All of it in friendly, complete sentences. `exam` asks four questions
with known answers, and is not ready.

## Objective

Let every question lead to the right document again.

## Constraints

- Keep `exam`, its image and its command unchanged.
- Do not change the documents or the programs. They are correct.
- Do not make exceptions for the four questions.

## Done when

- `exam` in namespace `akslab-app` is Ready.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal. Run
`akslab context` for resource names and the session kubeconfig, and `akslab check` to
validate.
