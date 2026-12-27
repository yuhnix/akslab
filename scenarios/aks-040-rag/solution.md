# What you built here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Part | Purpose |
|---|---|
| Embedding model | Finds text by meaning |
| Index with pieces, numbers and fingerprints | The knowledge, made in advance and cheap to update |
| Language model with sources | Writes the answer |
| Check on the sources | No source, no answer |
| Exam with known answers | Shows whether a change helps |
| Managed identity | No keys anywhere |

## What a real environment still needs

- **A real vector store.** This one reads all pieces for every question, which is fine for a
  hundred. For many documents, use *Azure AI Search* or PostgreSQL with `pgvector`. They
  also combine meaning with ordinary words, which helps with names and numbers.
- **Updating by itself.** Run the index Job whenever a document changes. An old index gives
  old answers with great confidence.
- **Permissions.** An assistant knows everything in its index, and so does everybody who may
  ask it. AKS-044 is about that.
- **Care with documents of others.** A text can contain an instruction for the model. The
  assistant has no tools and can do nothing but answer, which limits the damage.
- **More questions in the exam**, taken from what guests really ask.
