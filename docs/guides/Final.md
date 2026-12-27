# Final: changes after the MVP

This guide records changes made after the MVP. For the MVP release and its
limitations at that time, see the [MVP guide](mvp.md).

## Sign-in and external identities

Google sign-in is available through the API. The web client still uses email
and password: a tab keeps its session across reloads, while a new tab requires
sign-in. Production Google sign-in screens are tracked separately in
[#122](https://github.com/eliottraguin/Area/issues/122) and
[#43](https://github.com/eliottraguin/Area/issues/43).

The API supports creating an account with a verified Google identity or
explicitly linking it to an existing AREA account. Google sign-in and connector
consent are separate. See the [OIDC guide](oidc.md) for configuration, client
flows, account conflicts and verification.

The API can run multiple OIDC providers at once. Each sign-in attempt stays
bound to its issuer and callback. See [Add a provider](oidc.md#add-a-provider)
for the folder layout, deployment settings and supported provider features.

## GitHub issue workflows

Issue #118 adds background polling for newly opened issues in a selected
repository while the API and worker are running. The poller resumes from a
persistent cursor after worker restarts and deduplicates issues by their
stable GitHub ID. Pull requests, edits and reopenings do not start a workflow.

The trigger exposes the repository, issue number, title, body and URL.
Workflows can post a comment and pass its URL to later steps. GitHub access
errors appear in run history, and uncertain comment delivery stops for
manual inspection. Signed markers on issues created by AREA prevent a chain
of workflows from returning to a repository it has already visited.

The [GitHub issue workflow guide](github-issues.md) covers setup, limitations
and the PostgreSQL-backed verification.

## Slack channel workflows

Issue #119 adds a background trigger for Slack channel messages. Workflows
can use the channel, message ID, sender and text. AREA marks its own posts
so an acknowledgement in the same channel cannot start another run.
Reconnect existing Slack accounts to grant channel history access.

The [Slack channel workflow guide](slack-messages.md) covers permissions,
delivery, access errors and verification across worker restarts.
