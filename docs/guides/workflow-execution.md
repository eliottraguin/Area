# Workflow execution

What the worker does with an accepted run, and what the run history shows. The
reasons are in [ADR-0005](../adr/0005-workflow-engine.md); the code is in
[`server/internal/engine`](../../server/internal/engine).

## Order

A run keeps the workflow as it was when the event arrived: an edit only
applies to the next runs.

The worker records the trigger, runs the reactions in order, evaluates the
condition, then runs the reactions of the branch it chose. The reactions of the other branch are recorded as `skipped`.

After each node, the worker writes a checkpoint (table `run_checkpoints`,
one row per run and node) before it starts the next one.

## Values from earlier nodes

`{{ node.key }}` is replaced by that output of an earlier node, as plain data:
it is never evaluated, and a value that looks like a reference stays as it is.

**A missing value fails the node before its effect.** When the output has no
such key, or it is `null`, the node fails with `missing_value`, the message
names the field and the reference, nothing is sent, and the run is not
retried. An empty text is a value and is substituted.

## Conditions

| Operator | True when | Case |
| --- | --- | --- |
| `equals`, `not_equals` | the two texts are, or are not, identical | sensitive |
| `contains` | the left text contains the right one | sensitive |
| `contains_word` | the right word appears alone: `bug` matches `Bug`, not `debug` | ignored |
| `greater_than`, `less_than` | the numbers compare that way | |

`greater_than` and `less_than` fail the run with `invalid_value` when a side
is not a number.

## Failures and retries

A failed node stops the run: no later node runs.

| Failure | What happens |
| --- | --- |
| Transient (provider timeout, database error) | River retries the job, up to 4 attempts, waiting longer each time. The run stays `running`. |
| Permanent (`missing_value`, `invalid_value`, `reaction_unavailable`, or one a connector marks so) | The run is `failed` at once. |
| Last attempt | The run is `failed` with its last error. |

A new attempt, after a failure or a killed worker, skips the nodes that
succeeded and reads their stored outputs. Each reaction receives the key
`run_id:node_id`, the same on every attempt. One window stays open: a crash
after the provider accepted a call and before its checkpoint is written
performs the effect again, unless the provider honours the key.

A call to a connector is given 30 seconds, and an attempt of a run 10 minutes.

## Delegated workflows

The worker loads the workflow owner's encrypted grant for each service and
refreshes it when necessary. An explicitly rejected token is refreshed when
possible. A permanent provider rejection requires reconnection.

River scans enabled triggers on startup and approximately once a minute.
Each polling job carries only a workflow ID. The connector registers its
poller by capability in `registration.Workflow.Pollers`. The hooks module
loads the current owner, calls the poller, then commits the returned events,
cursor, runs and jobs together. Gmail stores the pending message IDs from a
provider page in the cursor and commits each message separately. Retries
resume from the last committed cursor.

The API reports `trigger_availability` separately from `enabled`. The
value is `unavailable` if the API lacks the trigger configuration,
`waiting_worker` if no live worker advertises its queue, `available` if
at least one does, and `unknown` if readiness cannot be checked. Enabling
an unconfigured trigger is refused. When the trigger is configured but all
workers are offline, activation is retained and polling resumes from that
activation time when a compatible worker returns.

Gmail starts with the inbox messages received since activation or the
latest consent, whichever is later. It records the mailbox history ID
before listing messages. Subsequent polls use [Gmail history](https://developers.google.com/workspace/gmail/api/reference/rest/v1/users.history/list)
and fetch new messages still in the inbox. If history expires, the worker
scans from the last sync with a one-minute overlap. Each message ID is
accepted once per workflow. Disabling stops new runs. Runs already queued
can finish. Re-enabling skips mail received while disabled.

The trigger exposes `message_id`, `from`, `subject` and `body`. It prefers
inline plain text and falls back to text extracted from HTML. It does not
download separate attachments. If the full Gmail response exceeds 8 MiB,
the worker fetches metadata only and supplies an empty body. A match in
the body alone will be missed in that case. An invalid or unsupported body
charset produces a failed run with `invalid_message_encoding` and no message
content, while other messages continue. The workflow owner can read valid fields
in run history, including for the false branch of a condition.

For GitHub `issue.create`, set `repository` to a test repository, `title`
to `{{ mail.subject }}` and `body` to `{{ mail.body }}`. Use synthetic mail
because the issue may be public. The body is limited to 500 characters. Titles
longer than 256 UTF-8 bytes are shortened at a character boundary and end in
`…`; this conservative byte limit may shorten non-ASCII titles below 256 characters.
The next node receives `number`, `title` and `url`. Slack delivery remains
unavailable.

Migration 00018 reserves each GitHub write by run and node before sending.
An explicit rate limit releases the reservation for retry. AREA respects the
provider's retry time for at most one hour after the first refusal, including
across worker restarts. A longer delay or exhausted window fails the run.
If the create request has an uncertain outcome, such as a lost network response
or an HTTP 5xx, the node fails permanently with `issue_outcome_unknown` and AREA
does not automatically repeat that write. GitHub may have created the issue.
Check the target repository manually before starting a new run. A crash can
likewise leave an unresolved reservation. Explicit rate limits and known
pre-send access failures follow their separate retry rules.

## Test Gmail to GitHub

Use a test inbox and a repository where the connected GitHub account can
create issues. Connect both services to the same confirmed AREA account
using the [OAuth setup](development.md). Keep the existing OAuth keys.
From the repository root, with Bash 4+, curl, jq and OpenSSL available:

```sh
docker compose up -d --build migrate api worker web
bash scripts/test-gmail-github.sh OWNER/REPO
```

Set `AREA_WEB_PORT` in your shell if the public port differs from 8000.
Enter your AREA credentials. The script creates a disabled workflow,
enables it with `PATCH /workflows/{workflow_id}` and prints a unique subject.
Send an unrelated message first, then one message with that exact subject
from another account. Leave both in the inbox. The unrelated message takes
the `else` branch. The matching message creates a **real GitHub issue** with
that subject and a fixed test description. No email body is published.

The script prints the run ID and issue URL. It attempts to disable the
test workflow and close its session on exit, including Ctrl+C or a five-minute
timeout. The workflow and run history remain available for inspection.
If the test times out, check `docker compose logs --since 10m worker` and the
repository before retrying. A timeout does not cancel queued runs.

For the MVP condition use `contains_word` with `{{ mail.subject }} {{ mail.body }}`
on the left and `bug` on the right. Put `issue.create` in `then`, with empty
`reactions` and `else` arrays. The integration test `TestGmailPollingToGitHub`
exercises this variant with PostgreSQL, River and simulated provider responses.

## Writing a connector

Implement `engine.Connector` for reactions and expose it in the connector's
`Register` function. Add the connector to the central list in
`server/connectors/connectors.go`; `WorkflowConfig` builds `engine.Connectors`
and the poller registry at startup:

```go
React(ctx context.Context, reaction engine.Reaction) (map[string]any, error)
```

- `reaction.Parameters` already holds the substituted values.
- Stop when `ctx` expires.
- Return the outputs the catalogue declares. They are stored and shown to the
  user: never put a token in them.
- Return an `*engine.NodeError` to give the user a code and a short message,
  with `Permanent` when a retry cannot help. The text of any other error is
  dropped, since it could hold a secret: the log only keeps its type.

For GitHub, `reactions.go` routes capabilities, `issues.go` creates issues and validates their
inputs and outputs, and `attempts.go` keeps issue reservations and rate-limit
recovery together. A future write should share these rules only if its provider
semantics also make a retry safe. Gmail's poller prepares cursor progress; the
hooks service commits that progress together with accepted events and jobs.

## History

`GET /workflows/{workflow_id}/runs` lists the runs, newest first.
`GET /runs/{run_id}` gives each node with its status, attempts, timestamps,
branch, outputs and error. Both only show the runs of the signed-in user.
