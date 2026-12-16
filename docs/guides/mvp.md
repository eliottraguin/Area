# MVP guide

What the MVP does on 2026-12-14, how it is built, and how to reproduce its
workflow: a new Gmail message containing the word `bug` creates a GitHub issue,
then posts the issue link to Slack
([scenario](../workflow/bug-report-mvp.md)).

- [Architecture](#architecture)
- [How a mail becomes a run](#how-a-mail-becomes-a-run)
- [Failures](#failures)
- [Run it](#run-it)
- [Reproduce both branches](#reproduce-both-branches)
- [Known limits](#known-limits)

## Architecture

```mermaid
flowchart LR
    web[Web client] --> caddy[Caddy]
    android[Android app] --> caddy
    caddy --> api[area api]
    api --> db[(PostgreSQL 18)]
    worker[area worker] --> db
    worker --> providers[Gmail, GitHub, Slack]
    api --> providers
```

`api` and `worker` are two processes from one Go image. The API serves HTTP and
never runs a workflow. The worker polls triggers and executes runs, taking its
jobs from a [River](../adr/0003-job-queue.md) queue stored in PostgreSQL. A
third command, `area migrate up`, applies the schema before both start, under
its own database role. Only Caddy is exposed.

| Part | Where to read | Code |
| --- | --- | --- |
| API contract, written before the code; server and client types are generated from it, and a test fails when they disagree | [`openapi.yaml`](../../api/openapi.yaml), browsable on `/docs` | [`internal/api`](../../server/internal/api) |
| Schema and roles | [database](database.md) | [migrations](../../server/internal/platform/database/migrations) |
| Catalogue of services, Actions and REActions | `GET /services`, `GET /about.json` | [`connectors`](../../server/connectors) |
| Saved workflows and their validation | [ADR-0005](../adr/0005-workflow-engine.md) | [`internal/workflows`](../../server/internal/workflows) |
| Hooks: events, deduplication, cursors | below | [`internal/hooks`](../../server/internal/hooks) |
| Execution and history | [workflow execution](workflow-execution.md) | [`internal/engine`](../../server/internal/engine) |
| Encrypted service grants | [development guide](development.md#service-authorization-design) | [`internal/connections`](../../server/internal/connections) |
| Health | [health checks](health.md) | [`internal/platform/health`](../../server/internal/platform/health) |

## How a mail becomes a run

1. **Poll.** About once a minute the worker lists the enabled workflows and
   queues one poll per workflow. The poll reads the mail received since
   activation with the owner's grant.
2. **Accept once.** The event, the cursor, the run and its job are written in
   one transaction. `hook_events` is unique on `(workflow_id, external_id)`,
   where `external_id` is the Gmail message ID, so the database refuses a second
   run for the same message. `TestDuplicateDeliveryAndRestartCreateOneRun` and
   `TestDuplicateHookEventsAreRejectedUnderConcurrency` cover it.
3. **Execute.** The worker runs the definition as it was when the event arrived.
   It writes a checkpoint after each node, so a retry or a restart skips the
   nodes that already succeeded.
4. **Read the history.** `GET /workflows/{workflow_id}/runs` then
   `GET /runs/{run_id}` give each node's status, attempts, outputs and error.

**Values between nodes.** `{{ node.key }}` names an output declared by an
earlier node. Unknown, later or other-branch references are refused when the
workflow is saved. The value is substituted as plain text and never evaluated.
If the provider returned nothing for it, the node fails with `missing_value`
before anything is sent. An empty text is a value.

**The condition** of the MVP compares `{{ mail.subject }} {{ mail.body }}` with
`bug` using `contains_word`: `Bug` matches, `debug` does not. A false condition
takes the empty branch, the reactions of the other branch are recorded as
`skipped`, and the run succeeds with no external effect.

## Failures

| What happens | Result |
| --- | --- |
| Provider timeout or database error | the job is retried, up to 4 attempts with growing delays; the run stays `running` |
| Missing or invalid value, unknown reaction, permanent provider refusal | the run is `failed` at once; later nodes do not run |
| The GitHub or Slack write has an uncertain outcome (lost response) | the node fails with `issue_outcome_unknown` or `message_outcome_unknown` and is not repeated; check the provider by hand |
| Provider rate limit | the write is released and retried, for at most one hour after the first refusal |
| Revoked or expired grant | the connection is marked `reconnect_required` |
| Worker stopped | queued runs stay in PostgreSQL and are executed when it returns |

A call to a connector is given 30 seconds, and an attempt of a run 10 minutes.
A failed GitHub node stops the run before Slack, so no message goes out with a
missing link.

## Run it

**Deployed:** <https://vps-15debcd3.vps.ovh.net/>, API under `/api`. Every push
to `main` that passes CI is deployed
([deployment guide](deployment.md)). Check which commit is running:

```sh
curl -s https://vps-15debcd3.vps.ovh.net/api/version
curl -s https://vps-15debcd3.vps.ovh.net/api/health
```

**Locally, from a clean checkout:**

```sh
cp .env.example .env   # then replace the change-me passwords
docker compose up --build --wait
```

| What | Address |
| --- | --- |
| Web client | `http://localhost:8000/` |
| API and its reference | `http://localhost:8000/api`, `/api/docs` |
| Confirmation mails (Mailpit) | `http://127.0.0.1:8025` |

Without OAuth variables the stack starts, but no service can be connected.

**Android:** install
[`area-latest.apk`](https://github.com/eliottraguin/Area/releases/download/android-latest/area-latest.apk)
as described in the [Android guide](android.md#install-it). The app shows the
server version and the service catalogue. The server address is fixed when the
APK is built.

**Test accounts you need:**

- a Gmail account to receive mail, added as a test user of the Google OAuth
  client, and a second address to send from;
- a GitHub account with a public repository made for tests;
- a Slack workspace and a channel you can post in, with its channel ID;
- one OAuth application per provider, set up as in the
  [development guide](development.md#service-authorization-design).

While the Google application is in Testing status, its refresh tokens expire
after seven days: reconnect Gmail before a demonstration.

## Reproduce both branches

The workflow is built in the web client. Reading the run history uses the API,
with `curl` and `jq`.

1. In the web client, create an account, confirm it with the code received by
   mail, sign in, and connect Gmail, GitHub and Slack on **Services**. Stay in
   that tab: the session belongs to it, and a new tab has none.
2. On **Workflows**, choose **Create a workflow**. Give it a name and pick the
   Gmail trigger *A mail was received*.
3. Check **Add a condition**. In **Value to test**, insert the mail's `subject`
   then its `body`. Choose the comparison **contains the word** and enter `bug`
   in **Compared with**. Then, under **Reaction if true**:

   | Reaction | Fields |
   | --- | --- |
   | GitHub *Create an issue* | `repository`: your test repository; `title`: insert the mail's `subject`; `body`: insert the mail's `body` |
   | Slack *Post a message* | `channel`: the channel ID; `message`: insert the issue's `title` and `url` |

   Leave **Reaction if false** empty. Save, then enable the workflow on the
   **Workflows** page.

4. From the second address, send two mails to the connected inbox. Use invented
   text only: the body is published in a public issue.

   | Subject | Expected |
   | --- | --- |
   | `Debug logs` (no standalone `bug` anywhere) | run `succeeded`, both reactions `skipped`, no issue, no message |
   | `Bug on the sign-in page` | one issue titled with the subject, then one Slack message with its title and URL |

5. Wait up to two minutes, then read the runs. The web client does not show
   them yet, so open an API session. `AREA` is the API address, and the
   workflow ID is the last part of the address of its edit page.

   ```sh
   AREA=http://localhost:8000/api      # or https://vps-15debcd3.vps.ovh.net/api
   ID=<workflow id>
   read -r EMAIL; read -rs PASSWORD
   TOKEN=$(jq -n --arg e "$EMAIL" --arg p "$PASSWORD" '{email:$e,password:$p}' |
     curl -sS "$AREA/sessions" -H 'Content-Type: application/json' -d @- | jq -r .token)
   auth="Authorization: Bearer $TOKEN"
   curl -sS "$AREA/workflows/$ID/runs" -H "$auth" | jq
   curl -sS "$AREA/runs/<run id>" -H "$auth" | jq
   ```

6. Disable the workflow on the **Workflows** page, then close the API session.

   ```sh
   curl -sS -X DELETE "$AREA/sessions/current" -H "$auth"
   ```

The same workflow can be created without the web client: its
[JSON definition](workflow-execution.md#mvp-gmail-to-github-to-slack) is sent
to `POST /workflows`.

[`scripts/test-gmail-github.sh`](../../scripts/test-gmail-github.sh) automates a
shorter check of the same chain, with a condition on a unique subject
([how to use it](workflow-execution.md#test-gmail-to-github-to-slack)).

These steps describe the procedure. Record the run IDs, the issue and the
message of a real execution in the MVP release evidence
([#45](https://github.com/eliottraguin/Area/issues/45)).

## Known limits

- **Clients.** The web client shows no run history. Android has no sign-in or
  workflow screens.
- **Sign-in.** The web client uses email and password. A tab keeps its session
  across reloads. New tabs require sign-in. [Google sign-in](oidc.md) is
  available through the API.
- **Triggers.** Only Gmail `message.received` is polled. GitHub `issue.opened`
  is declared in the catalogue but cannot be enabled.
- **Gmail.** A message over 8 MiB is read without its body, so a `bug` that is
  only in the body is missed. Attachments are not read.
- **GitHub.** The issue body is cut at 500 characters. The `public_repo` scope
  allows writes to any public repository of the account.
- **Slack.** Messages are posted as the connected user, one workspace per AREA
  account, 4,000 characters at most.
- **Operations.** Retry count and worker capacity are constants in the code.
  Failed runs cannot be replayed. A workflow cannot be deleted. Token keys
  cannot be rotated.
