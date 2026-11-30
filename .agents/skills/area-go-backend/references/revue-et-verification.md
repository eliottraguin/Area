# Backend Review, Testing, and Delivery

## Review the changed behaviour

| Area | Check as relevant to the diff |
|---|---|
| API | Mounted routes, middleware, permissions, JSON errors, and OpenAPI response conformance. |
| Data | Read scope, constraints, concurrency, atomic writes and enqueueing, and compatibility with the schema and existing data. |
| Worker and engine | Deduplication, context, checkpoints, timeouts, run status, recovery, and retry side effects. |
| Operations | Role configuration, migrations, startup and shutdown, status visibility, reproducible builds, and secret-free logs. |

- Prioritise findings that affect the product. Give severity, file and line, conditions, impact, and a focused fix. For conditional risks, identify the evidence needed. Limit the verdict to the reviewed diff.
- For example, a route returns 202 before a failed commit. The client sees acceptance even though the run and job may be missing. Verify the router returns an error and that no job survives rollback in a test database.

## Test at the relevant boundary

1. Read the repository scripts. Run gofmt on changed Go files, the module tests, and the configured linter or go vet. Use go test -race for changes to shared state when the environment supports it.
2. Test workflow rules in unit tests, Chi HTTP exchanges with httptest, transactions and migrations with PostgreSQL, and recovery with River. Reuse existing tests and add regression coverage when the current suite leaves a gap.
3. For cross-cutting changes, exercise a real entry point. Create a workflow, receive an event, verify the commit, observe the job, and read the status. Reproduce relevant failure cases and verify persisted effects.

## Deploy the roles reproducibly

- Follow the repository's Compose and CI setup. Build the release server image and start it in api and worker roles. Check the prerequisite migration role and Caddy routing when affected. Verify compatibility with the previous image if rollback is supported.
- For health, version, or release work, check PostgreSQL, the worker or hooks, and identity providers individually as required. Bound checks and keep sensitive data out of their output. Compare the expected version with the running version before confirming delivery.
- Report commands, observations, and outstanding checks. Identify prototype-only work if the product entry point does not yet exist.
