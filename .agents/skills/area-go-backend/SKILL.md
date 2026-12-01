---
name: area-go-backend
description: "Build, troubleshoot, and review the Epitech AREA Go backend. Use for Chi v5 and net/http, OpenAPI, PostgreSQL and pgx, SQL and migrations, River workers, workflows, hooks, connectors, accounts, sessions, administration, data privacy, testing, Docker Compose, and backend delivery."
---

# AREA Go Backend

## Start with the product and its decisions

1. Read the relevant repository instructions, go.mod, entry points, OpenAPI spec, migrations, and CI. Distinguish benchmarks and prototypes from shipped code. Check pinned versions and milestone scope before adopting a tool.
2. Follow the team's choice of Chi v5 for routing and standard net/http handlers and middleware. Decode and validate requests and encode responses at the HTTP boundary. If the project has no OpenAPI source yet, propose a version-controlled openapi.yaml. Use code generation only if the repository or team has adopted it.
3. Follow the repository's modular monolith design. One server image runs the same Go binary in the api and worker roles, with migrations applied first. Both roles share PostgreSQL, where River stores its jobs. Respect module interfaces and table ownership. Identify existing names and paths before creating or moving files.
4. If historical documents differ, follow the latest explicit decision and flag discrepancies that affect delivery. See the [architecture decision](https://github.com/eliottraguin/Area/blob/main/docs/technical_choices/architecture-choice.md) and the ADRs for [Go](https://github.com/eliottraguin/Area/blob/main/docs/adr/0001-backend-language.md) and [PostgreSQL](https://github.com/eliottraguin/Area/blob/main/docs/adr/0002-persistence-engine.md).

## Choose the workflow

- **Build or fix.** Trace the user flow through the server, business service, database, or worker. Make the smallest complete change, accounting for existing data, errors, cancellation, and concurrent attempts. Verify the entry point the product actually uses.
- **Review.** Examine the diff and its callers. Report findings by severity with file and line, conditions, impact, and a focused fix. Distinguish confirmed defects, risks to verify, and style preferences. Edit the code when the request includes a fix.
- **Diagnose or evaluate options.** Trace the request, transaction, enqueue, or job as appropriate. Correlate identifiers and support the decision with a trace, observable state, or test. Explain the trade-off and when to revisit it.

## Preserve guarantees

- Keep the contract and errors consistent for both clients. Enforce permissions on the server. Keep secrets out of responses, logs, and job arguments.
- When an event, run, and job must succeed together, write them in the same PostgreSQL transaction using River InsertTx. Confirm acceptance after commit. Distinguish duplicate events, job retries, and duplicate external effects.
- Reuse existing modules and primitives. Use the request or job context for blocking calls. Bound timeouts and preserve compatibility with existing data, queued jobs, and the previous deployment where required.

## Load relevant references

- [Chi and OpenAPI](references/chi-openapi.md) for routes, middleware, contracts, and HTTP responses.
- [PostgreSQL and migrations](references/postgresql.md) for pgx, queries, constraints, transactions, and schema deployments.
- [River worker](references/worker-river.md) for enqueueing, checkpoints, recovery, and retries.
- [Workflows, hooks, and connectors](references/workflows-hooks-connecteurs.md) for workflow models, the catalogue, events, and integrations.
- [Identity and user data](references/identite-et-donnees.md) for accounts, OAuth2 and OIDC, sessions, administration, and privacy.
- [Review, testing, and delivery](references/revue-et-verification.md) for verification, CI, Docker Compose, and operations.

## Verify the result

Run the checks relevant to the affected module. Exercise the success and error cases that could change through the router, a test database, or the real worker as appropriate. Report decisions that affect the team, commands, results, and blocked checks.
