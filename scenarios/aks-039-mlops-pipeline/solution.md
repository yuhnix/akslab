# What you built here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Part | Purpose |
|---|---|
| A Job per training | Repeatable work, with a log |
| A disk with a card per version | Which data, which fingerprint, how good |
| An exam on days that were never used for training | An honest number |
| A quality gate | A worse model never gets approval |
| The version as a setting of the Deployment | Somebody decides, and can go back |

This is MLOps: the same care that software gets, for something that is made from data.

## What a real environment still needs

- **Checks on the data itself.** A temperature of 80 degrees should stop the training before
  it begins.
- **Looking at reality.** An exam uses old days. Compare the predictions with real sales as
  well, every day. AKS-041 shows what happens otherwise.
- **Training on a schedule.** AKS-043 is about that.
- **A real registry.** *MLflow* and *Azure Machine Learning* do what your disk does, with
  permissions, a history and a web page. Azure Machine Learning can also run training Jobs
  in your own AKS cluster.
- **Graphics processors** for large models. AKS can make such nodes only while a Job needs
  them, which saves a lot of money. The steps stay the same.
