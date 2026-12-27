# Request: an assistant for guests

**From:** camping De Zeewind | **Approximate duration:** 45 minutes

> Our staff loves the assistant. It knows everything: the opening hours, but also what we do
> with complaints, and what everybody earns. Now we want the same thing for our guests, on a
> screen at the entrance. Only without the salaries, of course. My son says that you just
> have to tell it to keep those secret. I would feel better if it did not know them at all.

Nothing is broken. You decide how to build it.

## What is there

| Object in `akslab-app` | What it is |
|---|---|
| Deployment and Service `assistant` | The assistant of the staff. Asks `index` which document fits a question |
| Deployment and Service `index` | Knows all documents. Reads them from `/documents` when it starts |
| ConfigMap `documents-public` | What everybody may know |
| ConfigMap `documents-staff` | What only the staff may know |
| ConfigMap `rag` | The programs of both, for in `/code` |

## Requirements

- Guests get an assistant called `public-assistant`, and it uses an index called
  `public-index`. Both are a Deployment with a Service on port 8080, in the same namespace,
  with the same programs and the same image as those of the staff.
- `public-index` has only the documents of `documents-public`. Nothing else is mounted,
  apart from the programs.
- Only `assistant` can reach `index`. `public-assistant` cannot, not even after a mistake in
  its settings.
- The assistant of the staff keeps working.

The screen at the entrance comes later: nothing has to be reachable from outside the
cluster. The namespace enforces strict security settings for every Pod.

## Done when

- Both new Deployments run, and `index` answers only to `assistant`.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal. Run
`akslab context` for resource names and the session kubeconfig, and `akslab check` to
validate.
