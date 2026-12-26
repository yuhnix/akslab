# Hints

## Hint 1

An application that stops without a message was probably stopped by something else. Look
at `kubectl -n akslab-app describe pod` and read the block about the *last* state of the
container, not the current one.

## Hint 2

The reason and the exit code tell who ended the process. An exit code above 128 means:
ended by a signal. Subtract 128 and look up the number.

## Hint 3

Compare what the application may use with what it needs. `kubectl -n akslab-app get
deployment month-report -o yaml` shows a request and a limit. Which of the two reserves
room, and which one is enforced?
