# ADR-012: Browser interface

Status: Accepted  
Date: 2026-12-25

## Context

The plan deferred an optional browser interface. A page can spend money and delete resources, and any website or program on the computer can send requests to a local port.

## Decision

- `akslab web` serves one user on 127.0.0.1 while the command runs. There is no hosted service, account or background process, and the command line stays complete without it.
- Every request needs a random token that lives as long as the process. It is in the URL fragment and then in a header, not in a cookie, so other sites cannot use it. Other host names are refused, and the page loads nothing from elsewhere.
- The page calls the same engine. A launch needs a plan that was priced and checked at most ten minutes earlier; the server starts exactly that plan. Actions name the session they are meant for, and only one long operation runs at a time.
- There is no terminal in the page and no setting that weakens a limit. Enrolment and recovery remain commands.
- The page can install or update the expiry service, with a reviewed plan like a launch. An installation cannot be cancelled halfway, and removing the service remains a command, because labs depend on it.
- Plain HTML, CSS and JavaScript, embedded in the binary, without a build step. Goldmark renders the scenario text.

## Consequences

Someone who can read the terminal can use the page until the command stops. Remote use needs an SSH tunnel to the loopback address.
