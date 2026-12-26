# What you built here

The steps already contain all commands. This page shows how the parts belong together, and
what you would add before real customers use it.

## The result

| Part | Purpose |
|---|---|
| Azure OpenAI, without keys | The model |
| Managed identity with a federated credential | The agent signs in without a password |
| Role on one resource | It can use this model and nothing else |
| MCP server with a read-only role | The eyes of the agent |
| A Job with a limit | One investigation, and then it stops |

## What a real environment still needs

- **Tests.** Give the agent twenty known problems and count how often it is right. Repeat that for every
  change of model or instruction.
- **A trigger**, such as an alert from AKS-036, and a place where people read the answer.
- **Care with data.** Logs can contain personal data. Decide what may go to a model, and where it is
  processed.
- **A budget alert**, because a loop that never ends is no longer a theory.

Microsoft also offers ready-made agents for this work, such as the *agentic CLI for AKS*. They work the
same way: a model, a loop, and tools with permissions. You now know what to look at.
