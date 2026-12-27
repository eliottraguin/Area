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
`run_id:node_id`, the same on every attempt. Connectors must implement their
own external-effect guarantees. GitHub issue creation and Slack message
delivery reserve the write durably: an uncertain outcome stops the run for
manual verification instead of automatically repeating that write.

A call to a connector is given 30 seconds, and an attempt of a run 10 minutes.

## Worker outages and capacity

The API and the worker are separate processes. An accepted event is
acknowledged once its event, run and River job are committed in one
transaction, before any reaction runs: River stores its jobs in the PostgreSQL
database AREA already has, which is why it was chosen
([ADR-0003](../adr/0003-job-queue.md)). While the worker is stopped or busy,
accepted runs wait as `queued`. Events currently come from polling, which runs
in the worker: mail received during an outage is accepted when it returns.

| What happens to the worker | What happens to its runs |
| --- | --- |
| Stopped while idle | Queued runs start when it returns. |
| Stopped during a reaction | It has 10 seconds to finish, then is cancelled, which counts as an attempt. The run resumes after its last checkpoint. |
| Killed during a reaction | The run stays `running` until River rescues the job, 10 minutes after it started plus up to 30 seconds. |

In both interrupted cases, the reaction that was in progress is called again.
If a GitHub, Gmail or Slack write may already have happened, the run stops
with `issue_outcome_unknown` or `message_outcome_unknown`. A run whose
fourth and last attempt is killed stays `running`, because no worker is left to
mark it `failed`.

`AREA_WORKER_CONCURRENCY` sets how many runs one worker process executes at a
time, from 1 to 100 (default 10). Polling and confirmation mail have their own
queues.

| Limit | Value |
| --- | --- |
| Call to a connector | 30 seconds |
| Attempt of a run | 10 minutes |
| Other jobs (polling, confirmation mail) | 1 minute |
| Attempts of a run | 4 |

The outage, interruption and slow connector cases are tested in
[`outage_integration_test.go`](../../server/internal/engine/outage_integration_test.go).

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

For a shared grant, the worker checks the connection and the shared grant
before polling and again before committing the page. Changing a trigger's
service, capability or parameters starts polling from the edit time. Renaming
a workflow or changing only its reactions preserves the polling cursor.

A permanent trigger error is recorded in run history without advancing the
cursor or scheduling reactions. Further attempts for the same trigger and
grant are delayed by 2, 4, 8, 16, 32, 64, then at most 128 minutes. The delay
is stored in PostgreSQL and survives worker restarts. A successful poll clears
it; editing the workflow, re-enabling it, or renewing the connection makes the
new trigger or grant immediately eligible. The periodic scanner still runs
approximately once a minute, so the actual retry may occur slightly later.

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

For issue polling and comments, see [GitHub issue workflows](github-issues.md).

For GitHub `issue.create`, set `repository` to a test repository, `title`
to `{{ mail.subject }}` and `body` to `{{ mail.body }}`. Use synthetic mail
because the issue may be public. The excerpt is limited to 500 characters before the loop marker. Titles
longer than 256 UTF-8 bytes are shortened at a character boundary and end in
`…`; this conservative byte limit may shorten non-ASCII titles below 256 characters.
The next node receives `number`, `title` and `url`. Slack `message.post` accepts
a channel ID and message, posts as the connected Slack user, and returns
`channel` and `message_id`. The user must have access to the channel. The
message must be nonempty and contain at most 4,000 Unicode characters.

[Slack `message.posted`](slack-messages.md) reads new posts from one public or private channel.
Use a channel ID such as `C0123456789` and grant
[Slack history access](development.md#slack-consent-on-the-web). The worker
publishes `channel`, `message_id`, `user` and `text`. A Slack timestamp identifies
the message within its channel. Deduplication also includes the workspace and
workflow. AREA identifies its own posts by the Block Kit IDs attached when
sending, so the connected member's manual posts still trigger the workflow.

Migration 00028 coordinates Slack history reads in PostgreSQL. All workers
share one request per minute per workspace for `conversations.history`.
A longer Slack retry interval extends the wait. River reschedules deferred
reads without creating failed runs. Oversized responses reduce the next
page size while preserving the timestamp boundaries.

Slack also reserves each write by run and node. An explicit rate-limit response
releases the reservation and allows a retry within one hour of the first refusal.
For a lost response or another uncertain outcome, the node fails with
`message_outcome_unknown`; check the channel before starting another run. A
failed GitHub node stops the run before the Slack reaction.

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

## Gmail reactions

Connect Gmail with [read and send access](development.md#gmail-consent-on-the-web).
The worker sends plain text from the workflow owner's mailbox. Both reactions
are listed in the web and Android catalogues.

| Reaction | Required inputs | Outputs |
| --- | --- | --- |
| `mail.send` | `to` (one address), `subject`, `body` | `message_id` |
| `mail.response` | `message_id` (the Gmail ID of the source message), `body` | `message_id` of the reply, `thread_id` |

For a support acknowledgement, select the trigger's **Mail identifier** as
the original mail identifier and insert the GitHub step's **Link** in the
reply text. This example creates a public issue for each incoming message.
Only enable it with a dedicated test inbox and synthetic messages. Replace
`OWNER/REPO` before submitting it to `POST /workflows`.

```json
{
  "name": "Acknowledge incoming reports",
  "trigger": {"id": "mail", "service_id": "gmail", "capability_id": "message.received", "parameters": {}},
  "reactions": [
    {"id": "issue", "service_id": "github", "capability_id": "issue.create", "parameters": {
      "repository": "OWNER/REPO", "title": "{{ mail.subject }}"
    }},
    {"id": "reply", "service_id": "gmail", "capability_id": "mail.response", "parameters": {
      "message_id": "{{ mail.message_id }}", "body": "Track your report at {{ issue.url }}"
    }}
  ]
}
```

The reply reads the source headers in the connected mailbox. It uses
`Reply-To` when present, otherwise `From`. It keeps the subject, sets
`threadId`, and builds `In-Reply-To` and `References` from RFC message
identifiers as described in [Gmail's threading guide](https://developers.google.com/workspace/gmail/api/guides/threads).
An ambiguous recipient, missing source or unusable parent identifier stops
the step before sending. The worker never falls back to a new conversation.

### Delivery and loops

Migration 00026 follows the OIDC migration 00025. It reserves each Gmail
write by run and node. Repeated delivery of a trigger ID creates only one
run per workflow. Multiple enabled workflows can still process the same mail.

- A known rate limit (HTTP 429 or a rate-limit reason in HTTP 403) releases
  the reservation and honours `Retry-After` within one hour of the first
  refusal. A daily quota, Workspace policy or disabled Gmail API needs action
  before trying again. A missing scope requires renewed consent.
- A lost response, HTTP 5xx or existing reservation stops the write with
  `message_outcome_unknown`. If Gmail returns a reply ID without confirming
  the original thread, the error is `gmail_thread_unconfirmed`. Check **Sent**
  and the conversation before starting a new run.
- Gmail skips delivery status reports before creating a workflow run, even
  when a mail server omits the original AREA trace. The trigger checks MIME
  delivery status reports, failed-recipient headers and automatic bounces
  from mailer-daemon or postmaster. A subject line alone does not suppress
  a message. Nonstandard bounces without these signals can still trigger a run.
- AREA signs an opaque `X-AREA-Trace` header for each chain. A new recipient
  can process the mail once. A return to a previous sending account is
  ignored, including delivery to the same inbox. After 16 senders, the next
  send stops with `workflow_loop_detected`. The trace is excluded from
  templates and run history. This protection relies on a shared deployment
  key and preserved headers. The older `X-AREA-Automated` marker alone is
  trusted only on a message labelled `SENT`.

### Verify without external mail

Set `AREA_TEST_DATABASE_URL` to an isolated PostgreSQL 18 instance with
permission to create temporary roles and databases. From `server/`, run
the following checks with the provider HTTP transports simulated.

```sh
go test -count=1 -race ./connectors/gmail ./connectors/internal/effects
go test -count=1 -race ./connectors -run '^TestGmail(PollingToGitHub|ReplyRevocation)$'
go test -count=1 -race ./internal/api -run '^TestStartGmailAuthorization$'
```

The River test repeats a message ID across two history pages. It checks for
one GitHub issue and one reply containing its URL, addressed to the original
Reply-To in the same thread. The revocation test checks the failed run,
reconnection and successful processing of a new event. The database tests
skip when the test URL is unset.

## Test Gmail to GitHub to Slack

Connect Gmail, GitHub and Slack to the same confirmed AREA account using
the [OAuth setup](development.md). Use a test inbox, a repository where you
can create issues and a Slack channel where you can post. Replace `OWNER/REPO`
and `C0123456789` with the repository and channel ID. The script requires
Bash 4+, curl, jq and OpenSSL. Run it from the repository root.

```sh
docker compose up -d --build migrate api worker web
bash scripts/test-gmail-github.sh OWNER/REPO C0123456789
```

Set `AREA_WEB_PORT` in your shell if the public port differs from 8000.
Enter your AREA credentials. The script creates a disabled workflow,
enables it with `PATCH /workflows/{workflow_id}` and prints a unique subject.
Send an unrelated message first, then one message with that exact subject
from another account. Leave both in the inbox. The unrelated message takes
the `else` branch. The matching message creates a **real GitHub issue** with
that subject and a fixed test description, then posts the issue title and
URL to **the specified Slack channel**. No email body is published.

The script prints the run ID and issue URL. It reports success only when
the same run also records a Slack message ID for the requested channel.
Check the title and link in Slack. The script attempts to disable the
test workflow and close its session on exit, including Ctrl+C or a five-minute
timeout. The workflow and run history remain available for inspection.
If the test times out, check `docker compose logs --since 10m worker`, the
repository and the Slack channel before retrying. Queued runs can still finish.

The [isolated Gmail checks](#verify-without-external-mail) cover the Gmail
and GitHub steps without creating an issue or sending a message.

## MVP: Gmail to GitHub to Slack

Connect Gmail, GitHub and Slack to the same AREA account. Use a test inbox,
repository and Slack channel. The following definition can be sent as JSON to
`POST /workflows`, then enabled with `PATCH /workflows/{id}` and
`{"enabled":true}`. Replace the repository and channel ID with test resources:

```json
{
  "name": "Bug triage",
  "trigger": {"id": "mail", "service_id": "gmail", "capability_id": "message.received", "parameters": {}},
  "reactions": [],
  "condition": {
    "id": "check_bug",
    "left": "{{ mail.subject }} {{ mail.body }}",
    "operator": "contains_word",
    "right": "bug",
    "then": [
      {"id": "issue", "service_id": "github", "capability_id": "issue.create", "parameters": {
        "repository": "OWNER/REPO", "title": "{{ mail.subject }}", "body": "{{ mail.body }}"
      }},
      {"id": "notify", "service_id": "slack", "capability_id": "message.post", "parameters": {
        "channel": "C0123456789", "message": "{{ issue.title }}\n{{ issue.url }}"
      }}
    ],
    "else": []
  }
}
```

After activation, send synthetic mail containing the whole word `bug` in its
subject or body. Check the created issue and Slack message, and inspect the
run using the endpoints in [History](#history). A mail without the word follows
the empty else branch and creates neither effect. Disable the workflow after
testing; while enabled, other matching incoming mail can also create issues.
The mail body is published to GitHub, so never use confidential test content.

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

For GitHub, `reactions.go` routes capabilities and `issues.go` creates issues.
Slack uses the same registration pattern. The shared `connectors/internal/effects`
package persists reservations and rate-limit windows; each connector interprets
its own provider responses and decides when a retry is safe. Gmail's poller prepares cursor progress; the
hooks service commits that progress together with accepted events and jobs.

## History

`GET /workflows/{workflow_id}/runs` lists the runs, newest first.
`GET /runs/{run_id}` gives each node with its status, attempts, timestamps,
branch, outputs and error. Both only show the runs of the signed-in user.
