# Slack channel workflows

A teammate posts a report in a channel. AREA starts a workflow and replies
in the same channel, even with both AREA clients closed.

## Connect a workspace

Follow [Slack consent](development.md#slack-consent-on-the-web). Configure
the same OAuth app and token encryption key on the API and worker. Enable
PKCE and token rotation. Grant these **user** scopes to the Slack app.

| Scope | Purpose |
| --- | --- |
| `channels:history` | Read messages in public channels |
| `groups:history` | Read private channels the connected member belongs to |
| `chat:write` | Post as the connected member |

Reinstall the app after changing its scopes. On **Services**, reconnect Slack
to extend a previous posting-only grant. Incomplete consent leaves the
previous connection in place. The app does not need an Events API endpoint
or access to direct messages.

## Acknowledge a report

Copy the ID from the Slack channel details. The connected user must be able
to read and post in the test channel. In the web editor select the Slack
channel trigger, paste the ID and add a Slack posting reaction. The equivalent
`POST /workflows` body is below. Replace `C0123456789` with the test ID.

```json
{
  "name": "Acknowledge reports",
  "trigger": {
    "id": "report",
    "service_id": "slack",
    "capability_id": "message.posted",
    "parameters": { "channel": "C0123456789" }
  },
  "reactions": [{
    "id": "ack",
    "service_id": "slack",
    "capability_id": "message.post",
    "parameters": {
      "channel": "{{ report.channel }}",
      "message": "Thanks <@{{ report.user }}> for report {{ report.message_id }}"
    }
  }]
}
```

Enable it with `PATCH /workflows/{id}` and `{"enabled":true}`. The trigger
publishes four strings. The workflow owner can read these in run history.
Use synthetic data and check the destinations before mapping private text
to another service.

| Output | Example | Meaning |
| --- | --- | --- |
| `channel` | `C0123456789` | Selected channel ID |
| `message_id` | `1730000000.000123` | Slack message timestamp, unique within a channel |
| `user` | `U0123456789` | Member who posted the message |
| `text` | `The build is ready` | Text as returned by Slack, including Slack formatting |

## Detection and loop prevention

River scans on worker startup and approximately once a minute. The first
read starts at activation or the latest consent, whichever is later. Changing
channels starts a new scan at the edit time. A reaction-only edit preserves
progress. Messages sent while the workflow is disabled are skipped.

AREA reads [channel history](https://docs.slack.dev/reference/methods/conversations.history/)
in pages of up to 15 messages, newest first. It keeps the lower bound fixed
while paging backwards and resumes above the newest observed timestamp
when the scan completes. Each page commits the cursor, events, runs and
jobs together. The workspace, channel and exact Slack timestamp identify
one message per workflow across retries and restarts. Busy channels may take
longer to catch up. Migration 00028 shares a single history read per minute
across workers and workflows in each workspace, including for apps with a
higher Slack allowance. A longer Retry-After extends the wait. River delays
the job without recording a failed run. Delivery order is not guaranteed.

When a history response exceeds 1 MiB, the next request uses 7, then 3,
then 1 message with the same timestamp boundaries. A completed scan resets
the limit to 15. A single oversized message still produces an error so AREA
never silently skips it.

The trigger accepts member posts including file shares, `/me` and replies
broadcast to the channel. It skips bot posts, hidden and system events,
edits and deletions as separate events, and replies confined to a thread.
It reads the text available at poll time. A post deleted before detection
cannot be recovered. AREA does not download the shared files.

AREA sends each notification with a unique `area_notification_` block ID
followed by a UUID. The complete message remains available as fallback text.
The trigger recognizes it in Slack history even if the worker lost the
response to the write. A manual message from the same member still qualifies.
The block ID identifies an AREA notification. Protection relies
on Slack preserving the marked blocks. Upgrade all workers before enabling
the trigger. Earlier workers wrote unmarked messages.

## Diagnose an inactive trigger

Check `trigger_availability` for worker readiness. Inspect the trigger step in
`GET /runs/{id}` for provider errors. A failed read leaves the cursor in place
and skips the reactions. Repeated failures with the same code are grouped
until a successful page or a new trigger or grant. Permanent refusals use
the [polling backoff](workflow-execution.md#delegated-workflows).

| Trigger error | Next action |
| --- | --- |
| `slack_channel_unavailable` | Check the ID, workspace, membership and archive status. |
| `insufficient_permissions` | Check channel and workspace restrictions with an administrator. |
| `slack_missing_scope` | Add the history scopes, reinstall and reconnect. Existing posting access can still work. |
| `reconnect_required` | Reconnect on Services. A rejected shared grant also appears as `reconnect_required` on `GET /subscriptions` for its other owners. |
| `rate_limit_invalid` | Slack returned an invalid retry interval. AREA pauses polling before trying again. |
| `access_refresh_failed` | AREA could not renew the token. Check Slack availability if retries keep failing. |
| `slack_unavailable` or `invalid_slack_page` | The worker retries. Check Slack availability and whether the response exceeds the 1 MiB limit. |

If a **write** ends in `message_outcome_unknown`, check the channel before
repeating it. AREA keeps the write reservation to prevent a duplicate.

## Verify

With `AREA_TEST_DATABASE_URL` set to a [disposable PostgreSQL 18 instance](development.md#verify-the-oauth-implementation),
run these commands from `server/`.

```sh
go test -race -count=1 ./connectors/slack ./internal/hooks
go test -race -count=1 -v -run 'TestSlack' ./connectors
```

The integration test creates and activates the workflow through the API.
It runs two successive River clients and feeds the actual acknowledgement
blocks back into simulated Slack history with a redelivery. A full replay
after clearing the test cursor also leaves one run and one acknowledgement.
The same scenario with a lost write receipt reports `message_outcome_unknown`
and still creates only one run. Only provider HTTP is simulated.
A separate test checks channel denial, missing
scopes, revoked access, skipped reactions and subscription status.

For a live check, run the local Docker Compose stack with one worker, Bash, curl,
jq and OpenSSL. Use a dedicated quiet channel and an AREA test account with
Slack connected. From the repository root, replace the example channel IDs.

```sh
bash scripts/test-slack-messages.sh C0123456789
bash scripts/test-slack-messages.sh G0123456789 --denied
```

The first command asks you to send a unique test message manually, then
restart the worker after the acknowledgement. Run `docker compose restart worker`
in another terminal. The script uses `docker compose exec` to query PostgreSQL
for a new worker ID and a fresh cursor update covering the acknowledgement.
It waits up to five minutes for this proof before checking the run count.
Confirm exactly one acknowledgement in Slack.
The second command needs a channel inaccessible to the connected member.
It checks the failed trigger and skipped reaction. Both commands attempt
to disable their workflow and close the test session on exit. The workflows,
run history and live messages remain for inspection.
