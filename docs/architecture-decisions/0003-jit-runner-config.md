# ADR-0003: Just-in-time runner configs instead of registration tokens

**Status:** Accepted (2026-06-07)

## Context

GitHub offers two ways to register a self-hosted runner. With a registration token, the daemon copies the token into the guest, and GitHub's `config.sh` script registers the runner there. With a just-in-time (JIT) config, the daemon asks GitHub's API for a config that works for one runner and one job.

## Decision

runnyd signs in as a GitHub App, requests a JIT config for each guest, and passes only that config to the guest. GitHub removes the runner after its job.

## Rejected alternatives

- **Registration tokens.** The token can register more runners until it expires, and it would be in the guest where jobs run. runnyd would also have to remove the runner after every cycle.

## Consequences

- GitHub removes a JIT runner only after it finishes a job. If a runner never takes one, runnyd deletes its registration when it destroys the guest. Otherwise, GitHub would list the runner as offline.
- Changing an App's permissions doesn't change existing installations until someone approves the change. The App's settings can therefore show permissions that an installation doesn't have, so `runnyd -doctor` checks a token that GitHub issued.
