# Asynchronous Go Workers with River

## Configure the roles

- Locate the River producer and worker configuration. Register job types and workers at startup. Configure queues, capacity, and timeouts using the repository mechanisms. Use typed, stable job arguments limited to the required identifiers. Check decoding of already queued jobs when the format changes.
- When a run and job must exist together, record the event or run and deduplication state, and enqueue the job with InsertTx in the same transaction. Expose acceptance after confirming commit. Verify that rollback leaves no dependent records and that a duplicate event creates no new run.
- Follow the worker lifecycle. Start River, stop consuming with a bounded shutdown deadline, then close dependencies. Use the job context. For recurring tasks, verify River's scheduling strategy and the uniqueness guarantees the product must enforce.

## Run, resume, and replay

- Load the required state by identifier and use the workflow version expected by the run. Define what happens when a queued workflow is disabled. Record completed steps and resume at the next checkpoint according to the agreed model.
- Distinguish job uniqueness from reaction idempotency. After a timeout or crash, a remote action may already have occurred. Use a provider-supported idempotency key or reconciliation. Document conservative handling for uncertain outcomes.
- Classify errors, bound retries, and document delays. Make failures and attempts visible. Use the agreed River mechanism to replay exhausted jobs, retain the link to the original run, and verify permissions and recovery.
- Test enqueueing while a worker is stopped, recovery after restart, shutdown during a job, redelivery, and simulated remote effects where relevant. Distinguish queued and interrupted jobs and verify observed timings before documenting them.

- [River transactional enqueueing](https://riverqueue.com/docs/transactional-enqueueing)
- [River retries](https://riverqueue.com/docs/job-retries)
