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
refreshes it when necessary. A Gmail trigger checks mailbox access before
recording its first successful checkpoint. Hooks must already have supplied
the message. A rejected token requires reconnection.

For GitHub `issue.create`, set `repository` to a test repository, `title`
to `{{ mail.subject }}` and `body` to `{{ mail.body }}`. Use synthetic mail
because the issue may be public. The body is limited to 500 characters.
The next node receives `number`, `title` and `url`. Slack delivery remains
unavailable.

Migration 00018 reserves each GitHub write by run and node before sending.
An explicit rate limit releases the reservation for retry. A lost response,
server error or crash can leave an unresolved reservation. Check the target
repository manually on `issue_outcome_unknown` before starting a new run.

## Writing a connector

Implement `engine.Connector` and register it under its service identifier in
`engine.Connectors`:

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

## History

`GET /workflows/{workflow_id}/runs` lists the runs, newest first.
`GET /runs/{run_id}` gives each node with its status, attempts, timestamps,
branch, outputs and error. Both only show the runs of the signed-in user.
