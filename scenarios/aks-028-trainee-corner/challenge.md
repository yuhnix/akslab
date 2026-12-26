# Request: a place to practice

**From:** the team lead of the web shop | **Approximate duration:** 30 minutes

> On Monday three trainees start here. I want them to try things in the real cluster, but I
> also want to sleep at night. Can you give them a corner of their own? They may use a
> little, and never so much that the web shop suffers. Last year somebody started a
> container with full rights on the node; that must not be possible. And please make it
> easy: when they forget to say how much memory something needs, it should just work.

Nothing is broken. You decide how to build it.

## Requirements

- A namespace `trainees`.
- Everything in it together requests at most 1 CPU core and 2 GiB of memory, and there are
  at most 10 Pods.
- A Pod without any resource settings starts and gets sensible ones, for CPU and memory.
- The namespace refuses every Pod that does not follow the strictest Pod Security Standard.
- The web shop keeps running.

## Done when

- Namespace `trainees` works as described.

Try it like a trainee would: start something in it, and start something forbidden.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
