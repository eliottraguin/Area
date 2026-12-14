# ADR-0005: Interpret saved workflows in the worker and checkpoint every node

- **Status:** Accepted
- **Accepted on:** 2026-12-14
- **Date:** 2026-12-09
- **Deciders:** AREA team (four people)

## Why this record

The subject requires a record about the workflow engine. The checkpoint format and the retry rules are stored in the database, so a later change has to deal with runs already recorded.

## Context

A user builds a workflow in the web client: one trigger, reactions in order, and optionally one condition with two branches. The server saves it. Later a hook detects an event and a River worker has to turn the saved definition into effects at third parties: an issue created, a message posted.

Four things about the runtime are not settled by the ADRs we already have:

- who interprets the stored definition, and in what order nodes run;
- how a node reads data produced by an earlier node, and what happens when that data is missing;
- what is written when a node finishes, so that history explains the result and a restarted worker knows what is done;
- what a retry or an operator replay does with a run that already produced effects.

[ADR-0001](0001-backend-language.md) fixed the language and [ADR-0002](0002-persistence-engine.md) the database. [ADR-0003](0003-job-queue.md) chose River, which delivers jobs at least once and states that the engine checkpoints each node. This ADR says how, and why the engine is our own code instead of a workflow platform.

The subject asks for a workflow with at least four reaction nodes (the engine must not cap the length), durable execution (ENG-ASYNC), and bounded retries with no duplicate effect and a replayable dead letter store (ENG-RETRY).

## Decision drivers

- No effect is performed twice because of a redelivery, and no accepted run is lost.
- A user can tell which node failed and why, and which branch a run took.
- Data from third parties and from users is never executed as code.
- A saved definition runs the way it was validated: what the save step accepts, the worker can run.
- No component to operate beyond PostgreSQL and the two server roles.
- The engine is testable without a queue and without a network.

## Options considered

### Execution model

- **A. Interpret the stored definition in the worker, one node at a time (chosen).** The definition is data in PostgreSQL. The worker loads it, walks it in order and writes a row per node. Pros: one code path for every workflow, a checkpoint boundary at each node, no code generation. Cons: we write the interpreter and the substitution.
- **B. Store a general graph with edges and run it as a DAG.** Pros: room for merges and parallel branches. Cons: the save step has to reject cycles, merges and dangling edges anyway, since the product only needs a chain with one condition. A general graph adds the checks without adding a feature.
- **C. Compile each workflow to code or an expression language (CEL, JavaScript).** Pros: powerful conditions. Cons: user-controlled text becomes executable, which needs a sandbox and a security review the project has no time for.
- **D. Delegate to a durable execution engine (Temporal).** Pros: the strongest resilience. Cons: a server and a UI to run, a deterministic programming model, and payloads kept in its history. One generic Temporal workflow would still have to interpret our definition, so A is written anyway. See [backend-choice.md](../technical_choices/backend-choice.md#8-options-rejected-for-this-project) (option A8).

### Reading earlier outputs

- **E. A reference `{{ node.key }}` that names a declared output, substituted as plain text (chosen).** Only `node` and `key` are allowed, both checked against the catalogue when the workflow is saved.
- **F. An expression language** (JSONPath filters, functions, arithmetic). Pros: flexible. Cons: the same code-execution problem as C, and a save step that has to type-check expressions.

### Missing value at run time

- **G. Fail the node before its effect (chosen).** A reference whose key is absent or null in the output of a node that ran fails the consuming node with the code `missing_value`, naming the node, the field and the reference. Nothing is sent.
- **H. Substitute an empty string.** Pros: the run goes on. Cons: a message like `New bug: <empty> — <empty>` is sent to the team and cannot be unsent.

### Recording progress

- **I. One checkpoint row per finished node, written before the next node is chosen (chosen).** Table `run_checkpoints`, primary key `(run_id, node_key)`.
- **J. Keep the position in memory and re-run the whole job on a redelivery.** Pros: nothing to write. Cons: every redelivery repeats every effect.
- **K. Store only a run status and a cursor on the run.** Pros: one write. Cons: no per-node history, no output to read, and the cursor can say "node 2 done" without the output node 3 needs.

## Decision

We choose **A, E, G and I**.

**Execution order.** The worker loads the definition and runs the trigger's reactions in order, then the condition, then the reactions of the branch it selects. The condition compares two texts with one of a fixed list of operators (`equals`, `not_equals`, `contains`, `contains_word`, `greater_than`, `less_than`). There is no loop, no merge and no nesting, so the order is the shape of the definition and nothing is computed to find it. A run with an empty branch ends successfully.

**Key paths.** `{{ node.key }}` is replaced by the value of that output in the checkpoint of `node`. The resolver reads data only. The save step already refuses unknown, forward and cross-branch references, so at run time a missing value means the provider returned nothing for a declared key. That case fails the node (option G).

**Checkpoints.** After a node finishes, the engine writes its status, output, error and attempt count, and only then selects the successor. For the condition, the output records the branch taken, and the reactions of the other branch are recorded as `skipped` in the same transaction, so history lists every node. A node's checkpoint is the proof that its effect happened: its key `run_id:node_key` is also the idempotency key sent to the provider when its API accepts one.

**Failure and replay.** A failed node stops the run: no later node reads its missing output, so the Slack message of the MVP workflow is never sent without the issue URL. The job returns the error and River retries within the bounded policy of ADR-0003. After the last attempt the job is `discarded` and the run is `failed` with its last error. An operator replay calls `JobRetry`. The worker then skips nodes whose checkpoint is `succeeded`, runs the first node without one (or with a `failed` one, whose attempt count goes up) and continues. The run and node identifiers stay the same, so the trace of the replay continues the original one.

**Where it lives.** The `engine` module owns runs and checkpoints ([migration 00005](../../server/internal/platform/database/migrations/00005_engine.sql)). Its execution function takes the definition, a store and a connector port, not a River job, so a test drives it with a fake store and a fixed clock.

## One real operation under a rejected design

Take the MVP workflow ([bug-report-mvp.md](../workflow/bug-report-mvp.md)): a Gmail message creates a GitHub issue, then the issue link goes to Slack. The worker is killed with `SIGKILL` after GitHub answered and before Slack was called.

- **Under option J (no checkpoint).** River redelivers the job. The worker starts from the beginning and creates a second issue for the same email, then posts the Slack message of the second issue. The team sees two issues and, depending on timing, two messages. The history cannot say which one belongs to the run.
- **Under this decision.** The first attempt wrote a checkpoint for the GitHub node with the issue URL as output. The redelivered job finds it, skips the node, reads the URL from it and posts to Slack once. History shows the GitHub node with one attempt and the Slack node with two.
- **Under option H (empty substitution).** If GitHub's answer had no URL, Slack would receive an empty link and the run would succeed. Under this decision the run shows `missing_value` on the Slack node and nothing is posted.

One window stays open: a crash after the provider accepted the call and before the checkpoint is written. The idempotency key closes it only where the provider honours one. Each connector documents its case in ENG-RETRY ([#47](https://github.com/eliottraguin/Area/issues/47)).

## Evidence

[Architecture POC](../../benchmarks/architecture/) ([engine.go](../../benchmarks/architecture/engine.go)), 5 runs per variant, executor killed while processing. Each run has four simulated nodes. Full results: [backend-choice.md](../technical_choices/backend-choice.md#9-practical-evidence-poc).

| Metric | River, no idempotency key | River, key `run:node` |
|---|---|---|
| Accepted runs lost | 0 | 0 |
| Node side effects performed twice | 32 | 0 stored twice |

The 32 are the four nodes of the 8 runs held by the killed worker, executed again from the start. With the key, the table of effects holds one row per `(run, node)`. The POC records an effect only through its key, so it shows that the key prevents a duplicate, not that a per-node checkpoint resumes in the middle of a run.

**Limits.**

- The nodes are 20 ms sleeps, not provider calls. They never time out after the provider applied the effect, which is the window above.
- The POC engine always restarts from node 1. Checkpoint resumption, the condition, key paths and the missing-value rule are not covered by it. They are specified here and tested in [#38](https://github.com/eliottraguin/Area/issues/38), which adds the per-node traces for both branches and for an interrupted run.
- `SIGKILL` leaves PostgreSQL running. A database crash is covered by the persistence POC, not here.

## Consequences

- **Positive:** a run is explained by its rows: node, status, branch, output, attempts. A restarted worker resumes at the first node without a checkpoint. The same function runs under River, in a test, and later in a process started by `area all`.
- **Negative / accepted trade-offs:**
  - We own the interpreter, the substitution and the operators. A new operator or node kind is code and a migration of the catalogue, not configuration.
  - Failing on a missing value makes some runs fail that option H would have completed. We accept it: a visible failure that can be replayed is cheaper than a wrong message.
  - Checkpoint outputs hold third-party data, so they fall under the retention and deletion rules of SEC-GDPR and must not hold tokens.
  - The definition can change between a failed run and its replay. Checkpoints reference `node_key` without a foreign key so history survives, but a replay that meets a node no longer in the definition must stop with an explicit error instead of guessing.
- **Follow-up actions:**
  - Implement execution, checkpoints and the run and node endpoints in [#38](https://github.com/eliottraguin/Area/issues/38).
  - Decide per connector how an ambiguous outcome is handled ([#47](https://github.com/eliottraguin/Area/issues/47)).
  - Test the long path, the five-reaction definition and the missing-value rule in [#57](https://github.com/eliottraguin/Area/issues/57).

### Conditions for review

- Users need more than one condition, parallel branches or loops: reconsider option B.
- The retry and replay code grows beyond what we can test: reconsider option D, with a data converter that encrypts payloads.

## References

- [ADR-0001: backend language](0001-backend-language.md)
- [ADR-0002: persistence engine](0002-persistence-engine.md)
- [ADR-0003: job queue](0003-job-queue.md)
- [Backend decision](../technical_choices/backend-choice.md)
- [Additional requirements](../technical_choices/additional-requirements.md)
- [MVP workflow](../workflow/bug-report-mvp.md)
- Issues [#35](https://github.com/eliottraguin/Area/issues/35), [#38](https://github.com/eliottraguin/Area/issues/38)
