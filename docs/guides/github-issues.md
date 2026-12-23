# GitHub issue workflows

Connect GitHub using the [development guide](development.md). AREA requests
`public_repo` and accepts an existing `repo` grant. The connected user needs
access to the selected repository and permission to comment. Use a dedicated
public test repository with Issues enabled and avoid confidential data.

## Comment on a new issue

Create this workflow with `POST /workflows`, replacing both repository values.
Enable it with `PATCH /workflows/{id}` and `{"enabled":true}`.

```json
{
  "name": "Triage new issues",
  "trigger": {
    "id": "opened", "service_id": "github", "capability_id": "issue.opened",
    "parameters": {"repository": "example/triage"}
  },
  "reactions": [{
    "id": "reply", "service_id": "github", "capability_id": "issue.comment",
    "parameters": {
      "repository": "example/triage",
      "number": "{{ opened.number }}",
      "body": "Track triage at https://example.org/triage/{{ opened.number }}"
    }
  }]
}
```

The trigger supplies `repository`, `number`, `title`, `body` and `url`.
The reaction accepts a positive integer and nonblank text. Later steps can
use `{{ reply.url }}` to link directly to the new comment.

River scans on startup and roughly once a minute with both clients closed.
The first scan starts at activation or the latest grant, whichever is later.
GitHub filters by update time, so AREA checks creation time separately and
includes closed issues. Pull requests are ignored. Edits and reopenings do
not generate new events. The payload reflects the issue when read. GitHub
timestamps have second precision, so an issue created in the activation
second can fall before the activation timestamp.

Each page commits its cursor, events, runs and jobs together. A restart
resumes from the last committed page. Scans overlap by a minute and use
the GitHub issue ID per workflow to deduplicate. Offset pagination is not
a snapshot. Deletion or transfer during pagination can shift entries, and
issues removed before polling cannot be recovered.

## Delivery and failure history

Inspect the trigger in `GET /runs/{id}`. For a denied request, check repository
permissions and organization restrictions. A 404 can also mean the repository
is private or the name is wrong. Reconnect if the grant was rejected. The
worker retries temporary read failures and respects rate limits. A failed
read leaves the cursor unchanged and skips reactions. The same error code
appears once per workflow and activation until a page succeeds.

Comments use the [same write reservations](workflow-execution.md#delegated-workflows)
as issue creation. If GitHub might have accepted a comment, the step stops
with `comment_outcome_unknown`. Inspect the issue before retrying manually.

AREA appends a signed HTML comment after the issue excerpt on `issue.create`.
It is visible in the Markdown source. The trigger removes a verified marker
from the body and passes the trace privately to GitHub reactions. Creating
an issue in a repository already visited by the chain fails with
`workflow_loop_detected`. Chains are limited to 16 repositories. Protection
depends on preserving the marker and using the same AREA key. Comments do
not open issues.

## Verification

Run the following from the repository root with a local AREA stack, Bash,
curl, jq, OpenSSL and an authenticated GitHub CLI. The first command leaves
a real issue and comment on GitHub. Restart only the isolated worker when
prompted. The script waits 75 seconds and checks the run count and comment URL.
The second command tests a repository inaccessible to the connected account
without posting. Both commands disable their test workflow on exit.

```bash
bash scripts/test-github-issues.sh OWNER/TEST_REPO
bash scripts/test-github-issues.sh OWNER/INACCESSIBLE_REPO --denied
```

With `AREA_TEST_DATABASE_URL` set to a disposable PostgreSQL 18 instance,
run `go test -race -count=1 ./connectors -run TestGitHubIssueWorkflow` from
`server/`. This test starts two successive River clients and verifies that
the second read occurs. Only GitHub HTTP is simulated.
