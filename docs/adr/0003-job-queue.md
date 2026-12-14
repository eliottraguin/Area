# ADR-0003: Use River as the job queue

- **Status:** Accepted
- **Accepted on:** 2026-12-14
- **Date:** 2026-12-01
- **Deciders:** AREA team (four people)

## Why this record

The queue decides whether an accepted run can be lost, how retries behave and what has to be operated and backed up. It also replaces the hand-made `jobs` table that ADR-0002 first considered.

## Context

AREA runs hooks and workflows in the background, in a `worker` process separate from the `api` process. This is needed from the MVP: polling hooks must be scheduled without a client open, and an accepted run must survive a restart.

Constraints from the subject:

- ENG-ASYNC: the worker can be stopped, work queued, then restarted without losing it, and "an existing broker or job queue carries pending work".
- ENG-RETRY: bounded retries with growing delays that "do not require a broker", a dead letter store with replay, no duplicate side effect, and a configurable policy.

PostgreSQL is the database ([ADR-0002](0002-persistence-engine.md)). That ADR first considered a hand-made `jobs` table.

## Decision drivers

- No accepted run is lost, and a run and its job are written atomically.
- The queue counts as "existing" for ENG-ASYNC.
- Retries and dead letter work without a broker.
- Few containers to operate and back up on one VPS.
- Periodic jobs for polling hooks.

## Options considered

| | River (PostgreSQL) | Hand-made table | Asynq (Redis) | NATS JetStream | RabbitMQ | Temporal |
|---|---|---|---|---|---|---|
| Extra container | none | none | Redis | NATS | RabbitMQ | server + UI |
| Enqueue atomic with the business write | yes (`InsertTx`) | yes | no | no | no | no |
| Existing queue (ENG-ASYNC) | yes | debatable | yes | yes | yes | yes |
| Retry, backoff, dead letter | built in | to write | built in | partly to build | dead-letter exchange | built in |
| Periodic jobs | built in | to write | built in | to build | to build | schedules |
| Included in `pg_dump` | yes | yes | no | no | no | no |

- **River.** Pros: no extra component, transactional enqueue, native `pgx`, MPL-2.0. Cons: it shares the database with the business data, and interrupted jobs resume only after a rescue delay.
- **Hand-made table.** Pros: no dependency. Cons: retry, rescue and scheduling to write and test, and hard to defend as "existing".
- **External broker (Asynq, NATS, RabbitMQ).** Pros: queue load is separate from the database. Cons: one more component, and a dual write that needs an outbox.
- **Temporal.** Pros: the strongest resilience. Cons: a server and a UI to operate, a new programming model, and payloads kept in its history.

## Decision

We choose **River** because it is an existing queue that needs no extra component, and the event, the run and the job are committed in one PostgreSQL transaction. The API answers `202` after the commit.

Rules that come with it:

- Job arguments carry IDs, never tokens or other secrets.
- Delivery is at least once. The engine records a checkpoint per node and resumes after the last finished one. Each side-effecting REAction carries an idempotency key `run_id:node_id`, sent to the provider when its API accepts one. The remaining window (crash between the third-party call and the checkpoint) is documented per connector.
- The retry policy comes from configuration (`RETRY_MAX_ATTEMPTS`, `RETRY_BASE_DELAY`).
- After the last attempt, the job is `discarded` and the run is marked failed with its last error. Replay calls `JobRetry`, which allows one more attempt.
- Polling hooks use River periodic jobs, which only the elected leader schedules.

## Evidence

[Architecture POC](../../benchmarks/architecture/), 5 runs per variant, River v0.51.2 on PostgreSQL 17, executor killed while processing ([full results](../technical_choices/backend-choice.md#9-practical-evidence-poc)):

| Metric | In-process queue | River | NATS JetStream |
|---|---|---|---|
| Accepted runs lost (average) | 195.4 | 0 | 0 |
| Accept latency p50 (ms) | 3.52 | 5.16 | 3.67 |
| Node side effects performed twice, no idempotency key | 0 | 32 | 16 on average |
| Restart to every accepted run done (s) | never | 10.74 | 10.41 |

The nodes are simulated. The POC does not test the retry policy, the dead letter replay or periodic jobs.

## Consequences

- **Positive:** no broker to run; one consistent `pg_dump` includes the queue; ENG-ASYNC and ENG-RETRY are largely covered.
- **Negative / accepted trade-offs:** PostgreSQL is a single point of failure for the queue too. Re-deliveries are normal. An interrupted run waits for `RescueStuckJobsAfter` plus the rescuer interval (30 s), and this delay must be documented.
- **Follow-up actions:**
  - Run River's own schema migrations in the `migrate` role.
  - Set these explicitly, because the v0.51.2 defaults do not fit:
    - `DiscardedJobRetentionPeriod`: discarded jobs are deleted after 7 days by default, after which they can no longer be replayed. The value must match the run retention chosen for SEC-GDPR.
    - `MaxAttempts`: 25 by default.
    - `RescueStuckJobsAfter`: at least one hour by default. It must stay longer than the longest job.
  - Test the retry policy, the replay and a restore that contains pending jobs.

### Conditions for review

- Queue lag grows persistently under real load: move to an external broker with an outbox.
- Reliability becomes the dominant problem: reconsider Temporal.

## References

- [ADR-0002: persistence engine](0002-persistence-engine.md)
- [Job queue comparison](../technical_choices/backend-choice.md#71-job-queue)
- [Additional requirements](../technical_choices/additional-requirements.md)
- [River](https://riverqueue.com/docs)
