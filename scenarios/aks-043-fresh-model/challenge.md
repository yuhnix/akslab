# Request: a fresh model every Monday

**From:** flower stall Rozengeur | **Approximate duration:** 35 minutes

> Good morning! Our predictions come from a model that a student made two years ago. Since
> then we have many more sales figures, and there is a program that makes a new model from
> them. But nobody ever runs it. Can that happen by itself, every Monday at three at night?
> Our time, please. And be careful: once somebody installed a new model that was worse than
> the old one, and we sat there with four hundred tulips. So only a better one, please.

Nothing is broken. You decide how to build it.

## What is there

| Object in `akslab-app` | What it is |
|---|---|
| Deployment `predictor` | Predicts. It reads the model again for every question, so it needs no restart |
| ConfigMap `pipeline` | The programs. `train.py` makes a model; read its first lines |
| ConfigMap `history` | The sales figures, in `sales.csv`. The cash register keeps them up to date |
| Volume claim `models` | The disk where `predictor` looks for its model |

## Requirements

- Every Monday at 03:00, Amsterdam time, the program trains a model. It is called
  `weekly-training` and runs inside the cluster, in namespace `akslab-app`.
- A new model comes into use only when it does better than the one in use.
- A new training never starts while the previous one is still busy.
- Prove that it works: it has run successfully once. You do not have to wait until Monday.
- The predictions stay available.

The namespace enforces strict security settings for every Pod. The program expects its files
in `/code`, the figures in `/history` and the disk in `/models`. Use the same image as
`predictor`.

## Done when

- `weekly-training` is planned as described and has succeeded once.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal. Run
`akslab context` for resource names and the session kubeconfig, and `akslab check` to
validate.
