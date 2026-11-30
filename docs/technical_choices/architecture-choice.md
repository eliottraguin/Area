# Choosing the AREA Architecture

This document is about how we split the product into deployable parts: which processes we run, how they communicate and who owns which data. It also records the decisions that follow from that choice: job queue, internal structure, repository layout, clients and deployment.

The target stack uses Go with Chi v5 and `net/http` for the HTTP API, River for background jobs, and PostgreSQL 18 through `pgx` for business data and the queue. The web client uses React, TypeScript and Vite. The Android client uses React Native and Expo. Docker Compose runs the stack, Caddy serves the web client and proxies `/api`, and the project builds the APK with Expo and Gradle. See the [Go ADR](../adr/0001-backend-language.md) and the [persistence ADR](../adr/0002-persistence-engine.md).

## 1. Context and forces

### 1.1 What the subject imposes

We are a team of four with three milestones: Plan (week 1), MVP (week 4) and Final. Several sentences of the subject constrain the architecture directly:

| Subject requirement | Architectural consequence |
| --- | --- |
| "Hooks detect Actions and start the workflow without a client being open" | Something must run continuously on the server side, separate from HTTP requests. |
| "Hooks must avoid treating the same occurrence as a new event indefinitely" | Deduplication must be enforced by a store shared by every hook instance. |
| "Business logic and rules belong to the application server, which serves an OpenAPI description" | There is one server-side contract for both clients, with a contract test. |
| "Full-stack frameworks are strongly discouraged" | Clients and server stay separate codebases with an explicit HTTP boundary. |
| "Reproducibly buildable and runnable with Docker Compose" | Everything must run in Compose. The decomposition into containers is ours to choose. |
| "Hooks run autonomously, and business logic is isolated behind abstractions" | Business rules sit behind interfaces (ports) and not inside HTTP handlers or SQL. |
| "Survives its own failures, and can be handed to someone else" | The architecture must stay simple enough to operate and to hand over. |
| "The delivered stack must … produce an installable Android application" | The APK is built inside the reproducible pipeline (a container running `expo prebuild` and Gradle), not by a cloud service. |

### 1.2 What our selected features impose

Our 11 selected features total 21 points. Engineering contributes 11 points through ENG-TEMPLATES (3), ENG-ASYNC (3), ENG-RETRY (2), ENG-ADMIN (2) and ENG-ADR (1). Systems contributes 6 through SYS-RELEASE (2), SYS-BACKUP (2), SYS-HEALTH (1) and SYS-SECRETS (1). Security contributes 4 through SEC-GDPR (2) and SEC-CRYPTO (2). The final minimum for a team of four is 8 points. Every selected feature is planned for the final delivery.

The MVP targets a first subset of the common base and delivery of **SYS-SECRETS (1), ENG-ADR (1), SYS-HEALTH (1) and SYS-RELEASE (2)**, for 5 points. Set up SYS-SECRETS from the first commit, scan the full Git history and document revocation for any committed secret. At the MVP, the subject requires observable progress on at least one third of the selected catalogue points, or 7 of 21. The plan targets evidence for 10 points if ENG-ASYNC and ENG-RETRY can also be demonstrated (§11).

The acceptance criteria below weigh the most on the architecture:

| Feature | Milestone | Criterion that shapes the architecture |
| --- | --- | --- |
| SYS-HEALTH | MVP | The health endpoint reports separately "the database, the third party authentication providers and **whatever runs the hooks**", within one second. |
| SYS-RELEASE | MVP | Server and web images are built once per commit, tagged and pushed to a registry. A failed post-deployment check **rolls back without human action**. The release carries the installable APK. |
| SYS-SECRETS | MVP | Secrets reach containers "through the environment or an orchestrator secret mechanism, never through committed files or **baked images**". A fresh clone configured from `.env.example` starts a running product. No secret appears in **any service log**. |
| ENG-ADR | MVP | At least three records, one about the workflow engine; every member can describe the product under a rejected option. |
| ENG-ASYNC | Final | "A worker **separate from the application server** can be stopped, work queued, then restarted without losing that work." "An **existing** broker or job queue carries pending work." Capacity is configuration. |
| SYS-BACKUP | Final | Backups are "stored outside the database container". The evaluator destroys data and sees the restore. |
| SEC-GDPR | Final | Account deletion leaves no personal data "beyond what is documented" and revokes delegated tokens. Execution-record retention is enforced. |
| ENG-ADMIN | Final | A disabled user can no longer authenticate. AREA depending on a disabled service stop triggering. Administrative actions are audited. |
| ENG-TEMPLATES | Final | When an import fails because a subscription is missing or the file was tampered with, "**nothing is created**". |
| ENG-RETRY | Final | Bounded retries with growing delays that "do not require a broker" and "never require ENG-ASYNC". No duplicate side effect during a retry. Exhausted work goes to a **dead letter store**, from which the evaluator replays a run once the cause is removed. The policy is configuration. |
| SEC-CRYPTO | Final | Third-party tokens are encrypted with an **authenticated cipher**; the key lives "outside the source, the repository and the database". Key rotation is documented. A token altered by one byte is detected and refused. |

**ENG-ASYNC rules out the classic single-process monolith.** The subject explicitly asks for a worker separate from the application server. Even before that feature is delivered, the POC (§9) shows that a single process with an in-memory queue loses the work it had accepted when it crashes, which contradicts "survives its own failures". The real question is therefore which multi-process architecture to adopt, not whether to choose a monolith or microservices.

## 2. Options considered

Each option gets a name so the rest of the document can refer to it.

| Id | Option | In one sentence |
| --- | --- | --- |
| A1 | Single-process monolith | One binary and one container run the API, hooks and workflow engine as goroutines, with an in-memory queue. |
| A2 | Modular monolith, several roles | One codebase and one image run as several processes (`api`, `worker`), sharing PostgreSQL. A job queue stored in PostgreSQL (River) carries the work. |
| A3 | Modular monolith with an external broker | A2, but the work travels through a separate broker (NATS JetStream, RabbitMQ or Redis with Asynq). |
| A4 | Microservices | 6 to 9 services (identity, connections, catalog, workflows, triggers, executor, history, admin, gateway), each owning its database, communicating over HTTP and a broker. |
| A5 | Service-based architecture | 3 or 4 coarse services with separate codebases and images (API, hooks, executor, admin) sharing one database. This is the middle ground described by Richards and Ford. |
| A6 | Event-driven with event sourcing and CQRS | State is stored as an immutable log of events, and read models are projections of that log. |
| A7 | Serverless (FaaS) | Each Action or REAction is a function (OpenFaaS or faasd on the VPS) triggered by events or a scheduler. |
| A8 | Durable execution engine | Workflow execution is delegated to Temporal (or Restate, Hatchet, Inngest). Our code becomes workflow and activity definitions. |

An existing automation platform (n8n, Node-RED, Huginn) is not considered. It would replace the product we are asked to build, and the workflow model, key paths and hooks are the heart of the subject.

What each option looks like at runtime on our VPS:

```text
A1  [caddy] → [area: api + hooks + engine]                           → [postgres]
A2  [caddy] → [area api] ─┐
              [area worker: hooks + engine] ─┴→ [postgres: data + river_job]
A3  [caddy] → [area api] → [nats] → [area worker]                    + [postgres]
A4  [caddy] → [gateway] → identity | connections | catalog | workflows | triggers | executor | history | admin
                          (each with its own database) ↔ [broker]
A5  [caddy] → [api] [hooks] [executor] [admin] → [postgres shared]
A8  [caddy] → [area api] → [temporal server + ui] ← [area worker]    + [postgres x2 schemas]
```

## 3. Evaluation criteria

| # | Criterion | Weight | Why it matters for AREA |
| --- | --- | --- | --- |
| C1 | Fit with hard constraints | 3 | ENG-ASYNC (separate worker, existing queue), SYS-HEALTH, SYS-RELEASE, autonomous hooks, Compose, one OpenAPI contract |
| C2 | Data consistency | 3 | GDPR deletion, "nothing is created" on import, admin disable, idempotent hooks |
| C3 | Failure isolation | 3 | "a slow partner must not hold the whole product hostage", "survives its own failures" |
| C4 | Operating cost on one VPS | 2 | number of containers, images, secrets, databases to back up and to health-check |
| C5 | Delivery cost for four people | 3 | infrastructure code versus business code, learning curve, MVP at week 4 |
| C6 | Parallel work | 2 | the subject requires splitting work between members; clients and server are built in parallel |
| C7 | Security surface | 3 | where tokens, secrets and personal data travel; authentication between components |
| C8 | Testability | 2 | unit, functional and contract tests on every contribution |
| C9 | Evolvability | 1 | new connectors (HOWTOCONTRIBUTE), more workers, extracting a service later |
| C10 | Defensibility | 1 | every member must defend a decision; ENG-ADR asks what a rejected option would look like |

## 4. Scoring (0 to 5, weighted)

| Criterion | Weight | A1 Monolith | **A2 Modular + River** | A3 Modular + broker | A4 Microservices | A5 Service-based | A6 Event sourcing | A7 Serverless | A8 Temporal |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| C1 Hard constraints | 3 | 1 | **5** | 5 | 4 | 4 | 3 | 1 | 4 |
| C2 Consistency | 3 | 5 | **5** | 3 | 1 | 4 | 3 | 2 | 4 |
| C3 Failure isolation | 3 | 1 | **4** | 4 | 4 | 4 | 3 | 4 | 5 |
| C4 VPS operating cost | 2 | 5 | **4** | 3 | 1 | 3 | 2 | 1 | 2 |
| C5 Delivery cost | 3 | 5 | **4** | 3 | 1 | 3 | 1 | 2 | 3 |
| C6 Parallel work | 2 | 3 | **4** | 4 | 5 | 4 | 3 | 4 | 3 |
| C7 Security surface | 3 | 4 | **4** | 3 | 2 | 3 | 2 | 2 | 3 |
| C8 Testability | 2 | 4 | **5** | 4 | 2 | 3 | 3 | 2 | 4 |
| C9 Evolvability | 1 | 2 | **4** | 5 | 5 | 4 | 4 | 3 | 4 |
| C10 Defensibility | 1 | 2 | **4** | 4 | 4 | 3 | 4 | 3 | 4 |
| **Weighted total (/115)** | | 76 (66%), **eliminated by C1** | **100 (87%)** | 85 (74%) | 61 (53%) | 81 (70%) | 60 (52%) | 53 (46%) | 83 (72%) |

The scores are the team's judgment, and the team must review them before the defense. The POC in §9 measures the scores of C1, C2 and C3 for A1, A2, A3 and A4. A1 is eliminated whatever its total, because it cannot satisfy ENG-ASYNC, which is in our selection.

Justification of the scores that are not obvious:

- **A1, C1 = 1.** A1 meets the common base, SYS-HEALTH and SYS-RELEASE, but not ENG-ASYNC: there is no worker separate from the application server.
- **A1, C3 = 1.** A crash of the single process loses every accepted run still in memory (POC: 195 on average) and refuses every request until it restarts.
- **A4, C2 = 1.** Each cross-service operation (account deletion, template import, disabling a user) needs a saga or an outbox. Without one, the POC leaves 1,000 rows of personal data behind (§9, scenario B).
- **A4, C3 = 4, not 5.** Isolation is real at the process level, but the coupling remains at runtime. Saving a workflow fails as long as the service that owns subscriptions is down (POC, scenario C), exactly as in the monolith.
- **A3, C2 = 3.** The run is stored in PostgreSQL and the message in the broker. These are two writes that are not atomic together (dual write), so an outbox is needed to guarantee nothing is lost.
- **A8, C3 = 5.** Retries, timeouts and resumption after a crash are the very purpose of Temporal. The cost shows up in C4, C5 and C7: one more server, a new programming model, and payloads stored in Temporal's history.
- **A2, C9 = 4.** Modules are separated by interfaces, so a module can be extracted into a service later without rewriting its business logic. The POC makes this concrete: `saveWorkflow` is the same code in both topologies, and only the `Subscriptions` adapter changes.

## 5. Monolith versus microservices, point by point

The team started from this question. The table compares the two ends (A1, A4) with the option we retain (A2) on every aspect that matters for AREA.

### 5.1 Runtime and operations

| Aspect | A1 Single-process monolith | A2 Modular monolith, several roles | A4 Microservices |
| --- | --- | --- | --- |
| Deployables | 1 image, 1 container | 1 server image started in 2 roles (`api`, `worker`) | 6 to 9 images, plus a gateway and a broker |
| Containers on the VPS (with Caddy, Postgres, backup) | 4 | 5 | 12 to 16 |
| Databases | 1 | 1 | 1 per service (5 to 8), or 1 shared, which breaks the principle |
| Memory measured in the POC | 21 MB | 41 MB (2 processes) | 57 MB for 3 services only |
| Inter-module communication | function call | function call within a process, PostgreSQL between `api` and `worker` | HTTP or gRPC plus a broker, with serialization, timeouts and retries for each call |
| Latency added by the split | none | one SQL insert to enqueue (p50 5.2 ms in the POC) | one network hop per call. Negligible on localhost (POC: +0.05 ms at p50), significant once there are multiple hops |
| Scaling | everything or nothing | `worker` scales independently through configuration (`WORKER_CONCURRENCY`, replicas) | per service |
| Failure of a component | everything stops; in-memory work is lost | API keeps accepting work while the worker is down; nothing is lost | the rest keeps running, but every dependent call fails (temporal coupling) |
| Debugging a run | one log, one stack trace | two logs; one run ID correlates them | distributed tracing becomes almost mandatory (OpenTelemetry plus a collector) |
| Local development | `go run .` | `docker compose up` (Postgres) + `go run . api` + `go run . worker` | the whole stack or mocks; slow startup |
| Version skew | impossible | impossible: `api` and `worker` come from the same image and tag | real: services can be at different versions, so APIs must stay compatible |

### 5.2 Data and consistency

| Aspect | A1 | A2 | A4 |
| --- | --- | --- | --- |
| Transactions across modules | yes | yes: one database | no: saga or outbox, with eventual consistency |
| Enqueue and business write | same memory, nothing durable | **same transaction** (`InsertTx` in River): the run and its job exist together or not at all | dual write between the service database and the broker; an outbox is needed |
| Foreign keys and `ON DELETE CASCADE` | yes | yes | not across services |
| Account deletion (SEC-GDPR) | one transaction | one transaction (POC: 0 partial users) | one call per service; partial deletion if one is down (POC: 100 partial users, 1,000 rows left with direct calls) |
| "Nothing is created" on template import | one transaction | one transaction | a saga with compensation across workflows, connections and catalog |
| Hook deduplication | `UNIQUE (area_id, external_id)` | same constraint, shared by every worker | same constraint, inside the triggers service |
| Consistent backup | one `pg_dump` | one `pg_dump`, **queue included** (River jobs live in the same database) | N dumps that are not consistent with each other, plus the broker state, which is not in any dump |
| Join for the admin view (user + AREA + runs) | SQL | SQL | API composition or a replicated read model |

### 5.3 Team and project

| Aspect | A1 | A2 | A4 |
| --- | --- | --- | --- |
| Splitting work between members | by package, with merge conflicts if boundaries are not enforced | by module with explicit ports; clients are separated by the OpenAPI contract anyway | by service; Conway's law favors it, but with 2 or 3 people on the server, each person owns 3 or 4 services |
| Contract shown to the clients | one OpenAPI | one OpenAPI | one per service, then aggregated by the gateway for the clients (the subject requires one description of the server's API) |
| Infrastructure code to write | very little | little: two process roles, River configuration | gateway, service discovery, inter-service authentication, sagas or outbox, tracing, N Dockerfiles and pipelines |
| Learning value | low | moderate: queues, transactional enqueue, idempotency | high, but mostly on infrastructure rather than on the subject's problems |
| Handing the product over | easy | easy: one codebase, one diagram | difficult: N codebases, N configurations, distributed failure modes |
| Risk at MVP (week 4) | low, but ENG-ASYNC can never be delivered without restructuring | low; ENG-ASYNC progress is visible from the MVP | high: the infrastructure must exist before the first end-to-end workflow |

### 5.4 Security

| Aspect | A1 | A2 | A4 |
| --- | --- | --- | --- |
| Network exposure | one port behind Caddy | `api` behind Caddy; `worker` exposes nothing (or only its health on the internal network) | gateway exposed; N internal services on the Compose network |
| Authentication between components | none needed | none: PostgreSQL credentials | needed (service JWT or mTLS) |
| Least privilege | one process holds every secret | per-role secrets: `api` gets the OIDC secrets and session key; `worker` gets the OAuth client secrets used to refresh tokens; both get the token-encryption key | finest grain: only the connections service holds tokens |
| Where tokens and personal data travel | memory | PostgreSQL only; job payloads carry IDs, never tokens | HTTP bodies between services and broker messages, each to protect and to keep out of logs |
| Revoking a disabled user | immediate (session table) | immediate (session table shared by `api` and `worker`) | with stateless JWT between services, the user stays valid until the token expires unless a revocation list is propagated |

## 6. Impact on each feature

The "A2 design" column describes what we will build. The "A4 cost" column describes what microservices would add. Features delivered at the MVP come first; the others follow, and the design already accounts for them.

### 6.1 Delivered at the MVP

| Feature | A2 design (retained) | A4 additional cost |
| --- | --- | --- |
| **SYS-HEALTH** (1) | `GET /health` on `api` runs its checks in parallel, each with an 800 ms timeout: PostgreSQL (`Ping`), OIDC providers (discovery document, cached), and "whatever runs the hooks" (the worker writes a heartbeat row every 5 s; one older than 15 s means it is down). No connection string or stack trace appears in the answer. | The health endpoint must fan out to N services, the timeouts add up, and more dependencies must be listed. |
| **SYS-RELEASE** (2) | Exactly the two images the criterion names: `area-server` (both roles) and `area-web`, tagged with the commit SHA on GHCR. `GET /version` reports the version and commit embedded in the binary at build time, so the evaluator can match the running product to a release. The deployment pulls by tag, never builds on the target, runs migrations, then runs the post-deployment check (`/version` returns the expected commit and `/health` is green; the subject says this check "never requires" SYS-HEALTH, which does not forbid using it since we have it). On failure it redeploys the previous tag. Migrations follow expand then contract, so the previous image still works with the new schema. The APK is built in CI by a dedicated container (`expo prebuild --platform android`, then `./gradlew assembleRelease`, keystore injected at build time only) and attached to the release. | N images, a version matrix, coordinated rollback, or a compatibility guarantee for every inter-service API. |
| **SYS-SECRETS** (1) | Set up in week 1, before any credential exists. One `.env.example` lists every variable with a description and a harmless placeholder (Compose needs it anyway). The server reads its configuration from the environment only, and refuses to start if a required variable is missing. Each Compose service receives only the variables of its role. The `Dockerfile`s copy no `.env` file (`.dockerignore`), and the APK keystore is injected at build time only, so no image or release asset carries a secret. Log redaction lives in one shared `slog` handler (`ReplaceAttr`, plus `LogValuer` on secret types; slices of secrets must be wrapped in a dedicated type, since `LogValuer` is not applied to raw slice elements). `gitleaks` runs as a pre-commit hook and on the full history in CI from the first commit. The demonstration is a fresh clone started from `.env.example`, then a grep for known secret values in the logs of a full run. | More secrets (one database password per service, inter-service keys), N configurations to keep in sync, N logs to grep. |
| **ENG-ADR** (1) | This document splits into ADRs (§11). Fewer components means fewer but more substantial records. | More decisions to record (gateway, discovery, inter-service authentication, sagas). |

### 6.2 Delivered by the final milestone

| Feature | A2 design (retained) | A4 additional cost |
| --- | --- | --- |
| **ENG-ASYNC** (3) | `POST` answers `202` once the run and its River job are committed. The `worker` executes, with `WORKER_CONCURRENCY`, `JobTimeout` and per-connector HTTP timeouts. POC: worker killed, 200 runs queued, 0 lost. River is an existing job queue, which satisfies "an existing broker or job queue". **With A2, most of this feature is delivered by the architecture itself.** | Satisfied too, but the broker must also be operated, backed up and health-checked. |
| **ENG-RETRY** (2) | River retries a failed job a bounded number of times with growing delays: `MaxAttempts` and a `NextRetry` policy built from configuration (`RETRY_MAX_ATTEMPTS`, `RETRY_BASE_DELAY`), stated in the documentation before the evaluator provokes a failure. A retry resumes after the last checkpointed node, so finished nodes are never executed again. Each side-effecting REAction carries an idempotency key `run_id:node_id`, sent to the provider when its API accepts one and recorded with the checkpoint otherwise; the remaining window (crash between the third-party call and the checkpoint) is documented per connector. After the last attempt the job is `discarded` (River's dead letter state) and the run is marked failed with its last error; a view lists these runs and "replay" calls `JobRetry`. River lives in PostgreSQL, so retries need no broker and also work with both roles in one process (`area all`), as the criterion requires. The planned workflow-engine ADR records how retry, persistence and idempotence depend on each other (§11). | A retry policy and a dead letter queue per consumer in the broker, and idempotency keys that must survive every hop between services. |
| **SEC-CRYPTO** (2) | Only the connections module reads or writes tokens. It encrypts them with AES-256-GCM (Go standard library), a random nonce per encryption, and the connection and user IDs as associated data, so a ciphertext copied onto another row is refused. Each value is stored as `key_id ‖ nonce ‖ ciphertext`. The key comes from the environment (SYS-SECRETS), never from the repository or the database; `api` and `worker` receive it, the `backup` container does not, so dumps only hold ciphertext (which also answers SYS-BACKUP's token criterion). Rotation: `TOKEN_KEYS` holds several keys and `TOKEN_KEY_ACTIVE` names the one used for new writes; a River job re-encrypts the old rows, and the old key is removed once none use it. A failed authentication tag marks the connection as broken and asks the user to reconnect, with no fallback. Tokens use the secret type of SYS-SECRETS, so they never reach the logs. | Better isolation (only the connections service holds the key), but every service that needs a token calls it over the network. |
| **SYS-BACKUP** (2) | A `backup` container runs `pg_dump -Fc` on a schedule, encrypts the dump with `age`, and writes it to a host directory outside the database container. Each dump is checked (`pg_restore -f /dev/null`) to catch truncated archives. One script restores it. The dump also contains the queue: pending jobs come back on restore, which is safe because nodes are idempotent. The worst-case data loss equals the schedule interval. | N dumps not consistent with each other, plus the broker state; restoring one service can resurrect references that other services have deleted. |
| **SEC-GDPR** (2) | Export: the privacy module reads every table through the other modules' ports and writes one JSON file. Deletion: one transaction with `ON DELETE CASCADE` (POC: 0 partial users), plus a River job **inserted in the same transaction** that revokes third-party tokens (RFC 7009 where the provider supports it; local destruction otherwise, documented per provider) and retries if the provider is down. Retention: a River periodic job deletes runs older than N days. Backups: deleted data disappears when the backup rotates (stated delay = backup retention). | A saga across 5 or more services; the POC shows partial deletion without an outbox, and the outbox has to be written for every service. |
| **ENG-ADMIN** (2) | An admin module in the same API with a role middleware. Sessions are opaque and stored in the database, so disabling a user deletes their sessions and takes effect immediately (a long-lived stateless JWT would stay valid). Disabling a service sets a flag that the hooks and the engine read from the same database, so it also takes effect immediately. Admin DTOs never include tokens, and only the connections module can decrypt them. The audit row is inserted in the same transaction as the change, so no change can exist without its audit. | The "disabled" state must be propagated to every service (events plus local caches), and audit consistency must be maintained across services. |
| **ENG-TEMPLATES** (3) | Export: a versioned JSON file (`schema_version`) signed with HMAC-SHA256 (server key), with no credentials. Import: the workflows module validates the structure against a JSON Schema, then asks the catalog port (do the node types and keys exist?) and the connections port (is each service subscribed? if not, its name is reported). Everything happens in one transaction, so nothing is created on any error. | A distributed transaction across workflows, connections and catalog, with compensation to guarantee "nothing is created". |

### 6.3 Common base items influenced by the architecture

| Item | A2 design |
| --- | --- |
| OpenAPI and contract test | Both clients use one versioned OpenAPI description served by `api`, with browsable documentation. `kin-openapi` checks real responses, including errors, and `oasdiff` checks for breaking changes in CI (§7.7). |
| Sessions | Opaque session tokens stored in PostgreSQL, checked on every request. Logout, account deletion and admin disable all take effect immediately. |
| Login and OAuth callbacks | Users sign in to AREA locally or through OIDC. OAuth2 grants authorize AREA's connectors to access external services. Redirect flows use server-side, single-use `state`, exact redirect allow lists and PKCE as required by the flow. `golang.org/x/oauth2` and `coreos/go-oidc` are the proposed Go libraries. SEC-AUTH remains an optional catalogue extension (§11). |
| Service discovery (`about.json`) | Generated from the connector registry at startup, so there is no second hard-coded catalogue. |
| Hooks | **Polling:** a River periodic job on the leader enqueues one polling job per active trigger, with a cursor stored per AREA. **Webhooks:** received by `api`, verified, then enqueued. **Deduplication:** `UNIQUE (area_id, external_id)`. |
| Workflow engine | Runs in `worker`. Each node records its completion (checkpoint), so a re-delivered run resumes after the last finished node instead of replaying everything (see the POC, §9). |
| OAuth token refresh | `SELECT … FOR UPDATE` on the connection row during the refresh, so two workers cannot rotate the same refresh token at the same time. |

## 7. Sub-decisions that follow from A2

### 7.1 Job queue

The common base already needs durable background work, before ENG-ASYNC is delivered: polling hooks must be scheduled without a client open, and an accepted run must not vanish when the process restarts (POC A). The queue is therefore part of the MVP.

The [persistence ADR](../adr/0002-persistence-engine.md) considered a hand-made `jobs` table with `FOR UPDATE SKIP LOCKED`. ENG-ASYNC calls for an existing queue, so the project uses River, a maintained PostgreSQL job queue. The API can persist the event, run and job in one PostgreSQL transaction through `InsertTx`, then confirm acceptance after the commit.

| | River (PostgreSQL) | Hand-made table | Asynq (Redis) | NATS JetStream | RabbitMQ | Temporal |
| --- | --- | --- | --- | --- | --- | --- |
| Extra container | none | none | Redis | NATS | RabbitMQ | Temporal server + UI (+ database schema) |
| Enqueue atomic with the business write | **yes** (`InsertTx`) | yes | no (dual write) | no (dual write) | no (dual write) | no (dual write; workflow start is separate) |
| Counts as "existing" (ENG-ASYNC) | yes | debatable | yes | yes | yes | yes |
| Retry, backoff, dead letter | built in (`discarded` state, `JobRetry` to replay) | to write | built in (archived) | MaxDeliver, then to build | dead-letter exchange | built in |
| Periodic jobs (polling hooks) | built in, leader only | to write | built in | to build | to build | schedules |
| Recovery after a worker crash | job rescued after `RescueStuckJobsAfter` plus the rescuer interval (30 s) | to write | lease expiry | `AckWait` | connection loss, immediate | activity timeouts |
| Included in `pg_dump` | yes | yes | no | no | no | in Temporal's database |
| Go support | native (pgx v5) | — | native | official client | `amqp091-go` | official SDK |
| License | MPL-2.0 | — | MIT | Apache-2.0 | MPL-2.0 | MIT |

Decision: **River**. A broker brings throughput we do not need at AREA's volume, plus a dual write we would have to compensate. Temporal is the strongest alternative for resilience, but it costs a server, a new programming model, and history storage that holds payloads. We keep it as the condition for review in §10.

### 7.2 Process roles

| Role | Content | Replicas | Exposed |
| --- | --- | --- | --- |
| `api` | REST API, OpenAPI, OAuth and OIDC callbacks, webhooks, admin, health | 1 (more possible: no state outside PostgreSQL) | yes, behind Caddy |
| `worker` | River client: workflow runs, polling jobs, token revocation, retention, refresh | 1 to N (`WORKER_CONCURRENCY` per replica) | no |
| `migrate` | one-shot `area migrate up` before `api` and `worker` (`depends_on: condition: service_completed_successfully`) | job | no |

We do not need a separate scheduler: River periodic jobs only run on the elected leader, so there is never a double schedule, even with several workers.

The same binary also accepts `area all`, which runs both roles in one process. It is convenient for local development and tests; the Compose stack always runs `api` and `worker` as separate containers from the MVP on, which is what ENG-ASYNC will be evaluated on.

### 7.3 Internal structure: modules and ports

```text
server/
  cmd/area/            main: area api | area worker | area migrate
  internal/
    identity/          accounts, local login, OIDC, sessions, roles
    connections/       service subscriptions, OAuth tokens (only module that decrypts them)
    catalog/           connector registry → about.json, declared keys of each node type
    workflows/         model, save-time validation, key paths, templates
    engine/            run execution, conditions, substitution, checkpoints
    hooks/             polling, webhooks, deduplication
    admin/             admin area, audit
    privacy/           export, deletion, retention
    platform/          config, logging (redaction), health, HTTP server, River setup
  connectors/          github/, gmail/, … one package per service, registered at startup
```

Each module exposes a Go interface (its port) and keeps its tables to itself. No other module reads `connections` tables directly; it calls `connections.Tokens`. A dependency-rule linter (`depguard` in `golangci-lint`, or `go-arch-lint`) enforces these boundaries in CI. **Without that enforcement, a modular monolith decays into an ordinary one.** It is the main risk of this choice. Shopify describes the same discipline ([Deconstructing the Monolith](https://shopify.engineering/deconstructing-monolith-designing-software-maximizes-developer-productivity)).

The alternatives were layers (`handlers/`, `services/`, `repositories/`), which are simple but cut across features and get every member editing the same three folders, and vertical slices per endpoint, which are close to modules but finer than we need. Modules by business domain match how we will split the work.

### 7.4 Hook detection

| Strategy | Pros | Cons | Use |
| --- | --- | --- | --- |
| Polling | works with every API, no public URL needed, easy to demonstrate | latency equals the interval; consumes API quota | default |
| Webhooks | immediate, saves quota | needs a public HTTPS URL (fine on the VPS, not in local Compose), signature verification, registration and cleanup | services that offer them (GitHub, …) |
| Hybrid | best of both | two paths to test | webhooks plus a slow catch-up poll |

In every case the event goes through the same deduplicated insert, then a run job is enqueued in the same transaction.

### 7.5 Repository layout

The monorepo layout is `server/`, `web/`, `mobile/`, `packages/api-client/`, `packages/i18n/`, `deploy/` and `docs/`. The TypeScript projects use pnpm workspaces. Both clients use the same OpenAPI description as the HTTP contract tests. The planned tools are `openapi-typescript` and `openapi-fetch` for the shared API client and i18next for the shared translations. Exact versions follow the manifests, the lockfile and the Android build toolchain. A contract change and its client updates can land in one pull request, and SYS-RELEASE tags a single version. A polyrepo would require cross-repository versioning of the contract.

### 7.6 Clients

| Option | Assessment |
| --- | --- |
| **React + TypeScript + Vite SPA and React Native + Expo for Android** (retained) | Both apps share API types and translations. The web client uses semantic HTML for the builder. The Android build produces an installable APK. |
| Expo for the web too (`react-native-web`) | One codebase, but web accessibility through `react-native-web` needs more manual work, and the builder exists only on the web. |
| Next.js | A full-stack framework, which the subject discourages. We do not need SSR. |

**The web builder uses a vertical list of steps.** The workflow has one trigger, a linear chain and at most one condition with two branches that neither nest nor merge. The editor can show the two branches side by side when space allows. A node canvas (`@xyflow/react`) remains a possible later improvement with a higher cost for keyboard interaction, focus and screen-reader announcements.

The WCAG AA audit covers both clients. On the web, verify keyboard navigation, focus, reflow at 320 px, zoom at 200% and screen-reader behavior. On Android, verify the delivered APK with TalkBack. Web automation such as `eslint-plugin-jsx-a11y` and `@axe-core/playwright` can catch regressions alongside manual checks. The stack proposal identifies shadcn/ui or React Aria Components as candidates for accessible web controls, with TanStack Table for ENG-ADMIN tables.

**Expo constraints to handle from week 1:**

- Use an Expo **development build** (`npx expo prebuild`, `npx expo run:android`) to test the native OIDC redirect with `expo-auth-session` and PKCE.
- The APK must come out of our own pipeline, not EAS: a CI container with Node.js, a JDK and the Android SDK runs `expo prebuild` and `./gradlew assembleRelease`. Gradle needs a lot of memory; we limit its parallelism in `gradle.properties` so the build does not get OOM-killed on CI runners.
- The mobile client lets the user configure the server address, as the subject requires. The fixed native redirect scheme sits in the server's allow list whatever that address is. Test the login callback with a development build and verify that the release APK installs and runs.
- The MVP plan validates the web and backend workflow before connecting the minimal Android client. The Android milestone demonstration covers sign-in and workflow consultation on the APK, using the configured server. Record the build and authentication checks for the corresponding milestone.

### 7.7 API contract

**Chi v5 and `net/http` are the HTTP stack.** Chi groups routes and composes standard middleware. Go handlers decode JSON requests, validate inputs and encode JSON responses. Both clients consume a single versioned OpenAPI contract covering parameters, payloads, response statuses, content types and errors. The API serves the description and browsable documentation.

**The proposed implementation starts with a versioned `openapi.yaml`.** Confirm its repository path, documentation UI and generation tools with the team. Server-side code generation is optional and still open.

| | Design first: `openapi.yaml` + `oapi-codegen` (strict server) | Code first: Huma v2 (on `chi`) |
| --- | --- | --- |
| Source of truth | the YAML file, reviewed before any code | Go types of each operation; the description is generated |
| Drift between code and description | generated interfaces can catch handler signature mismatches at compile time | generation uses the declared operation types, while raw responses can differ from them |
| Clients working in parallel | contract available as soon as the YAML is merged | contract available as soon as the operation is **declared** (types and route, with an empty handler), before it is implemented |
| Effort for a team new to Go | hand-written YAML, verbose; generated code to read | less code: request validation, RFC 9457 errors and a browsable docs UI come built in |
| Contract test required by the subject | `kin-openapi` validates real responses against the YAML | `kin-openapi` validates real responses against the generated description |

The comparison records Huma as a code-first alternative. In CI, exercise routes mounted on Chi with `net/http/httptest` and validate real success and error responses against the versioned description with `kin-openapi`. Check the status, content type and body, including a deliberate mismatch to demonstrate that the test fails. Run `oasdiff` on pull requests to report breaking contract changes.

### 7.8 Edge and deployment on the VPS

```text
Internet → Caddy (TLS, serves area-web static files, reverse-proxies /api) → api
                                                          worker, postgres, backup: internal network only
```

| Option for SYS-RELEASE | Automatic rollback | Assessment |
| --- | --- | --- |
| **Compose + deploy script** (retained) | the script runs the post-deployment check and redeploys `IMAGE_TAG=<previous>` if it fails | stays exactly within "Docker Compose"; simple; we write the rollback logic ourselves (about 40 lines) |
| Docker Swarm, single node (`docker stack deploy`) | native: `update_config.failure_action: rollback` driven by the healthcheck | same Compose file format, rollback built in, but it is a second tool to learn and to explain |
| Kamal | `kamal rollback <version>` | zero-downtime deploys, but Kamal replaces Compose on the server |
| Watchtower | none | pulls `latest`, so it is not traceable; rejected |
| k3s | native | SYS-K8S is not selected; too much for one VPS |

Fallback: if the script's rollback proves fragile at the MVP, we switch to single-node Swarm, which reuses the same Compose file.

The release flow for SYS-RELEASE, end to end:

```text
contribution  → CI: lint, tests, OpenAPI contract checks, build, gitleaks
merge to main → build area-server and area-web once for the commit, tag with the SHA, push to GHCR
              → deploy: pull by SHA, migrate, check /version and /health, roll back to the previous SHA on failure
tag vX.Y.Z    → GitHub release: changelog since the previous tag, image references, APK built in its container
```

The Android build container uses compatible versions of Node.js, the JDK and the Android SDK. It runs `expo prebuild --platform android` and Gradle with signing material injected at build time. Record the build command, APK path and installation check for the release.

If release-please creates the version tags, it needs a dedicated token: a tag pushed with the default `GITHUB_TOKEN` does not trigger the release workflow.

### 7.9 PostgreSQL access and migrations

The product targets PostgreSQL 18 through `pgx`. The POCs ran on PostgreSQL 17. Pin the deployment version in Compose and match schema features to that version. Modules own their tables and use relational constraints and transactions for invariants, with JSONB for variable workflow parameters where appropriate.

Keep schema and SQL queries in the repository. The team still needs to decide whether to use `sqlc` for typed queries and confirm the migration tool. The persistence ADR lists Goose and golang-migrate as candidates. Run migrations through the `migrate` role before starting `api` and `worker`. Keep the schema compatible with the previous images throughout the rollback window.

## 8. Options rejected, for this project

- **A1, single-process monolith.** It fails ENG-ASYNC by construction: there is no separate worker. It also loses accepted work on a crash: in the POC, killing the only process lost 195 accepted runs on average, and 200 requests were refused during the outage. It stays the shape of our local runs and tests (`area all`, both roles in one process, but still on the durable River queue).
- **A3, modular monolith with a broker.** Every guarantee we need already exists in A2 without an extra container. The broker would add a dual write, a component to back up and health-check, and state that `pg_dump` does not capture. In the POC, NATS did not lose anything, but it delivered nothing for about 5 s after the restart, until `AckWait` released the messages held by the dead worker.
- **A4, microservices.** Their benefits (independent deployment and scaling, team autonomy) require teams and load we do not have. Their cost falls exactly on our features: releases need coordination (SYS-RELEASE), GDPR deletion, template import and admin disable all become distributed transactions, and backups become inconsistent. At four people, the infrastructure would eat the time of the business logic. Fowler: "don't even consider microservices unless you have a system that's too complex to manage as a monolith" ([MicroservicePremium](https://martinfowler.com/bliki/MicroservicePremium.html), [MonolithFirst](https://martinfowler.com/bliki/MonolithFirst.html)).
- **A5, service-based.** It keeps the shared database, so transactions still work, but it splits the codebase and multiplies images and pipelines, and gains nothing over A2, whose roles already give the same runtime split from one image.
- **A6, event sourcing.** Immutable events conflict with SEC-GDPR (deleting personal data from an append-only log needs crypto-shredding), and projections add eventual consistency to every screen. We keep the useful part: execution records are append-only.
- **A7, serverless.** Hooks need long-lived schedulers. Running FaaS on a VPS means operating OpenFaaS or faasd ourselves, and cold starts and per-function packaging bring nothing at our scale.
- **A8, Temporal.** It is the best option for resilience, but it adds a server, a UI and a database schema to operate, and its deterministic workflow model is hard to learn. Payloads (third-party data, possibly tokens) are stored in its history, which concerns SEC-GDPR and SYS-SECRETS unless we encrypt them with a data converter. The user-defined workflow model would also have to be interpreted by one generic Temporal workflow. We keep it as the reference if reliability becomes the dominant problem (§10).

## 9. Practical evidence (POC)

The POC lives in `benchmarks/architecture/`. One Go binary plays every role. The topologies differ only in how the processes are split and where the work is queued.

```sh
nix develop                      # Go, psql
cd benchmarks/architecture
docker compose up -d --wait      # postgres:17 (5 databases) and nats:2 (JetStream)
go build -o bin/archbench .
./bin/archbench bench -repeat 5  # scenarios A, B, C; -only river,nats to filter
docker compose down -v
```

Each process is started from the binary (`serve` or `svc` subcommands), killed with `SIGKILL` to simulate a crash, and restarted. Logs go to `$TMPDIR/archbench-<name>.log`.

**Scenario A: asynchronous execution, worker killed (ENG-ASYNC).** A run is a trigger followed by 4 reaction nodes, each simulating a 20 ms third-party call. Each node writes an `executions` row every time it runs (what a REAction without protection would do to a third party) and an `effects` row guarded by an idempotency key `run:node`. Procedure: 300 runs are accepted with 8 concurrent clients. When 100 are done, the executor is killed at a random point within the next 100 ms. 200 more runs are submitted during the outage, then the executor is restarted, and the bench waits until the queue is empty, re-deliveries included. Variants: A1 (a single process with an in-memory channel), A2 (`api` + `worker` with River) and A3 (`api` + `worker` with NATS JetStream).

**Scenario B: account deletion while a component is down (SEC-GDPR).** 200 users each have 2 subscriptions, 3 workflows and 10 runs, and the first 100 ask for deletion. A2: one process and one database, killed halfway through the batch, then restarted, after which the client retries what failed. A4: identity, workflow and history services, each with its own database, with history down during the batch. The A4 variants are direct calls and a transactional outbox. Once an account is gone, a retry gets `404`, since the user could no longer authenticate to retry.

**Scenario C: coupling.** Saving a workflow requires checking the user's subscription, which another module owns. A2 makes an in-process call through the `Subscriptions` port, and A4 makes an HTTP call to identity. The business code is identical. Measured: 2,000 saves, then 200 saves with the subscription owner down.

### Measured results (2026-11-25, 5 runs per variant)

Values are averages, with the minimum and maximum in parentheses when they differ. Machine: Intel i9-13900HX (32 threads), 32 GB RAM, Docker 29.8, PostgreSQL 17, NATS 2 (JetStream, file storage), Go 1.26.8, River v0.51.2, nats.go v1.56.0.

#### Scenario A: asynchronous execution, worker killed (ENG-ASYNC)

| Metric | A1 Monolith, in-process queue | A2 API + worker, River (PostgreSQL) | A3 API + worker, NATS JetStream |
| --- | --- | --- | --- |
| Processes | 1 | 2 | 2 |
| Runs accepted before the crash | 300 | 300 | 300 |
| Accept latency p50 (ms) | 3.52 (3.46 to 3.58) | 5.16 (5.03 to 5.25) | 3.67 (3.42 to 3.95) |
| Accept latency p99 (ms) | 21.15 (18.74 to 23.25) | 29.74 (29.11 to 30.47) | 26.69 (22.33 to 30.02) |
| Requests refused during the outage (of 200) | **200** | 0 | 0 |
| Runs accepted during the outage | 0 | 200 | 200 |
| Accepted runs never executed (lost) | **195.4 (193 to 196)** | **0** | **0** |
| Node side effects performed twice (no idempotency key) | 0 | 32 | 16 (4 to 22) |
| Finished runs with a missing or duplicate effect (idempotency key) | 0 | 0 | 0 |
| Runs still pending when the executor restarted | 195.4 (193 to 196) | 396 | 395.8 (395 to 396) |
| Restart to first completed run (s) | never | **0.11** (0.11 to 0.13) | **4.89** (4.85 to 4.94) |
| Restart to outage backlog done (s) | never | 9.94 (9.79 to 10.00) | 10.41 (10.38 to 10.45) |
| Restart to every accepted run done (s) | never | 10.74 (9.97 to 13.78) | 10.41 (10.38 to 10.45) |
| Restart to queue empty, re-deliveries included (s) | n/a (queue lost) | 14.69 (12.78 to 18.53) | 10.41 (10.38 to 10.45) |
| Resident memory, all processes (MB) | 21.3 | 40.4 | 39.5 (+ the NATS server) |

#### Scenario B: account deletion while a component is down (SEC-GDPR)

| Metric | A2 Modular monolith (1 DB) | A4 Microservices, direct calls | A4 Microservices + outbox |
| --- | --- | --- | --- |
| Deletion requests failed on first pass (of 100) | 48 (46 to 50) | 100 | 0 |
| Users partially deleted right after the batch | **0** | 100 | 100 |
| Retries answered 404 (account already gone) | 3.4 (1 to 5) | 100 | 0 |
| Users partially deleted after recovery | **0** | **100** | 0 |
| Personal-data rows left after recovery | **0** | **1,000** | 0 |
| Time from restart to zero personal data (s) | 0.32 (0.26 to 0.36) | never | 0.93 (0.86 to 0.99) |

#### Scenario C: saving a workflow that depends on another module

| Metric | A2 Modular monolith (in-process port) | A4 Microservices (HTTP port) |
| --- | --- | --- |
| Processes / databases | 1 | 3 |
| Saves succeeded (of 2,000) | 2,000 | 2,000 |
| Save latency p50 (ms) | 3.51 (3.46 to 3.54) | 3.56 (3.49 to 3.71) |
| Save latency p95 (ms) | 5.28 (5.24 to 5.32) | 5.32 (5.29 to 5.39) |
| Save latency p99 (ms) | 7.33 (5.47 to 14.56) | 5.61 (5.54 to 5.72) |
| Throughput (saves/s, 8 clients) | 2,054 (1,976 to 2,086) | 1,971 (1,906 to 1,997) |
| Saves failing when the subscription owner is down (of 200) | 200 | 200 |
| Resident memory, all processes (MB) | 22.0 | 56.6 |

### Reading the results

- **Durability (A).** The single-process monolith loses every run that was still in memory: 195 on average, accepted with a `202` and then never executed. It also refuses all 200 requests made during the outage. Both queues lose nothing, and the API keeps accepting work while the worker is down, which is exactly the ENG-ASYNC criterion. A crash-recovery scan at startup would save the monolith's runs, but that scan is a hand-made database queue inside the API process, which is A2 without a separate worker and without an existing queue.
- **Re-deliveries (A).** Both queues are *at least once*. River replayed 32 node side effects in every run: the 8 runs held by the killed worker were executed again **in full**, at attempt 2. Our explanation, which we have not verified in River's source: River records completions in batches every 50 ms, so the killed worker held runs that were finished but not yet recorded. NATS replayed between 4 and 22 side effects, from runs killed partway through. With the `run:node` idempotency key, no finished run has a missing or duplicate effect. Without it, a mail would be sent twice. **This is the strongest result of the POC: whichever queue we choose, REActions must be idempotent, and the engine must checkpoint each node.**
- **Resumption (A).** River restarts work in 0.11 s, because queued jobs are fetched immediately. The interrupted jobs come back once the rescuer runs (`RescueStuckJobsAfter` = 5 s, then a rescuer interval of up to 30 s, fixed inside River), which gives 12.8 to 18.5 s here. NATS does not deliver anything for 4.9 s: `MaxAckPending` is saturated by the dead worker's unacknowledged messages until `AckWait` (5 s) expires. Each queue has a resumption delay to configure and to document in the failure semantics.
- **Accept cost (A).** Enqueueing with River costs 1.6 ms more at p50 than the in-memory channel: it is one more insert in the same transaction. A user does not notice it. NATS is cheaper to enqueue, but it is a second, non-atomic write.

- **Deletion (B).** The modular monolith never leaves a user half-deleted. A request either committed entirely or not at all, and a retry finishes the job. The 1 to 5 retries answered `404` are requests whose transaction committed just before the kill, so the client never received the response, yet nothing was left behind. Microservices with direct calls leave all 100 users half-deleted. Their account is gone, so they cannot retry, and 1,000 rows of execution history (mail subjects, in our seed) remain with no owner: a GDPR violation that nobody can see from the product. The outbox fixes it in under a second after the restart, but it is code (a table, a relay, retries) that every cross-service operation would need.
- **Coupling (C).** The HTTP hop costs nothing measurable on one machine: +0.05 ms at p50, and throughput within 4%. **Latency is not an argument against microservices here, and isolation is not an argument for them.** When the subscription owner is down, the 200 saves fail in both topologies. A4 keeps other endpoints up (history, for example), but the main user path still fails. Microservices use 2.6 times more memory for 3 services; the full decomposition would have 8 or 9.

### Limits of the protocol

- One machine, localhost network: real inter-service latency is underestimated, which favors A4 in scenario C.
- `SIGKILL` simulates a process crash. The architecture POC keeps PostgreSQL running. See the [persistence POC](../adr/0002-persistence-engine.md) for database durability tests.
- The microservice variants have 3 services instead of 8 or 9, and no gateway, broker or tracing, which also favors A4.
- The NATS variant does not demonstrate the dual write (a crash between the PostgreSQL commit and the publish). The risk follows from the design, but it was not provoked.
- The monolith of scenario B is killed in the middle of the batch, while in A4 a service is down for the whole batch. The two failures are not identical, but each one is the most likely failure of its topology.
- Simulated nodes are 20 ms sleeps. Real third-party calls are slower and fail more often, which makes re-deliveries more frequent, not rarer.

## 10. Decision

**A2 is a modular monolith with separate `api` and `worker` processes from one Go image.** A one-shot migration prepares PostgreSQL before either process starts. Chi v5 and `net/http` serve the shared, versioned OpenAPI contract, with `openapi.yaml` proposed and the generation tooling open (§7.7). River runs jobs against the same PostgreSQL database through the worker. Business modules communicate through ports and a linter enforces their boundaries. The React/TypeScript/Vite web client provides the step-list builder. The React Native/Expo client delivers an Android APK. Compose deploys the stack behind Caddy on the VPS, with automatic rollback on a failed deployment check.

Reasons specific to AREA:

1. **It meets ENG-ASYNC with no extra component.** The worker is separate, the queue is an existing library, and the POC shows 0 lost runs after a crash, against 195 for a single process with an in-memory queue.
2. **It serves the MVP features directly.** Two images match SYS-RELEASE exactly, with no version skew between roles; SYS-HEALTH reports the database and the worker separately; SYS-SECRETS has one configuration to document and one log format to redact.
3. **Consistency where our features need it.** GDPR deletion, template import, admin disable and enqueueing each fit in one PostgreSQL transaction (POC B: 0 partial users), and SYS-BACKUP gets one consistent dump that includes the queue.
4. **Room to evolve.** Ports make extracting a service a change of adapter (POC C), not a rewrite.

### Accepted consequences

- PostgreSQL is a single point of failure for the API, the worker and the queue. SYS-HEALTH must report it, and SYS-BACKUP must restore it.
- **Re-deliveries are normal.** After a worker crash, a run can be executed twice (POC A: 32 node side effects replayed with River, 4 to 22 with NATS). REActions must therefore be idempotent: an idempotency key when the third party supports it, and a per-node checkpoint so the engine resumes after the last finished node.
- Resuming a run that was interrupted mid-execution takes up to `RescueStuckJobsAfter` plus 30 s (River's rescuer interval). Runs that were only queued resume immediately (POC A: 0.11 s; 12.8 to 18.5 s for the interrupted ones). This delay must be stated in the failure semantics documentation.
- Module boundaries are only conventions unless the linter enforces them. Setting up `depguard` is part of the MVP.
- Migrations must stay backward compatible (expand, then contract), otherwise the automatic rollback of SYS-RELEASE restarts an old image on a new schema.
- The mobile client needs Expo development builds and a containerized Gradle build from week 1; Expo Go is not enough for the login flow, and the APK is part of the release.

### Conditions for review

- If runs per minute exceed what PostgreSQL absorbs as a queue (measured through River's queue lag), we move to A3 with an outbox.
- If retries, timeouts and resumption become most of the engine's code, we prototype A8 (Temporal) as a replacement for the engine.
- If a module needs a different language, scaling or release cycle (for example an AI node), we extract it as a service behind its existing port.

### What the product would look like under a rejected option (ENG-ADR)

- **Under A4:** a gateway in front of 8 services, a broker, 8 databases, 8 pipelines. Account deletion becomes an event `UserDeleted` consumed by every service through an outbox, so the export would be assembled by calling every service. The MVP would probably contain the infrastructure and one workflow.
- **Under A8:** a generic Temporal workflow interprets our workflow model, and each REAction is an activity with its retry policy. ENG-ASYNC and ENG-RETRY come almost for free. Temporal's history must be encrypted and purged for SEC-GDPR, and SYS-BACKUP covers a second schema.

## 11. Follow-up

### ADRs to extract (ENG-ADR)

Keep the existing [Go ADR (0001)](../adr/0001-backend-language.md) and [persistence ADR (0002)](../adr/0002-persistence-engine.md). Assign the next available numbers in `docs/adr/` when adding the records below.

| ADR topic | Decision | Source |
| --- | --- | --- |
| Application architecture | Modular monolith with separate API and worker roles | §5, §8 |
| Job queue | River and transactional job insertion | §7.1 |
| Workflow engine | Run model, per-node checkpoints, failure and redelivery semantics | §6, POC A |
| Deployment | Compose and a deploy script with rollback | §7.8 |
| Identity and sessions | Local sign-in and OIDC for AREA, delegated OAuth2 for connectors, and opaque sessions in PostgreSQL | §5.4, §6.3 |

ENG-ADR requires at least three substantive records and explicitly includes one about the workflow engine. Prioritize documenting the monolith, River and the engine for the MVP.

### Evidence for the Plan and MVP

The week-one Plan includes backend, persistence and frontend choice reports with security criteria and exploratory code. Build on that evidence for the MVP.

1. **Backend.** Mount a Chi route using `net/http`, serve the versioned OpenAPI description and demonstrate a real success response and a real error response. Show that a deliberate status or body mismatch fails the contract test.
2. **Persistence.** Use the PostgreSQL, SQLite and MongoDB comparison in the persistence ADR. Demonstrate that the run and its River job commit together, then stop the worker, enqueue a run and show it completing after the worker restarts.
3. **Frontend.** Use the web and Android comparisons to explain the two clients. Demonstrate the OpenAPI client, the web step editor and the installable Android APK with the milestone's sign-in and consultation flow.

Confirm the OpenAPI file path and tooling, the migration tool, and the external services and accounts needed for the demo. Assign the acceptance criteria and planned evidence for the 21 selected points to the delivery calendar.

### Delivery plan by milestone

The four MVP delivery targets account for 5 points. To meet the threshold of 7 of 21 points, the plan also calls for observable progress on ENG-ASYNC and ENG-RETRY, with demonstrations on the product.

| Feature | Points | Target at the MVP | Target by the final milestone |
| --- | --- | --- | --- |
| SYS-SECRETS | 1 | **delivery target** with a complete `.env.example`, secrets injected through the environment, `slog` redaction, `gitleaks` in pre-commit and on the history in CI, plus fresh-clone and log checks | kept clean as new connectors add credentials (each new variable goes into `.env.example` in the same pull request) |
| ENG-ADR | 1 | **delivery target**: at least three substantive ADRs, including one on the workflow engine | kept up to date (status, superseded records) |
| SYS-HEALTH | 1 | **delivery target** with separate dependency results and a response under one second even if PostgreSQL is down | — |
| SYS-RELEASE | 2 | **delivery target** including an installable APK and a demonstrated automatic rollback | — |
| ENG-ASYNC | 3 | **observable progress** with a separate worker, durable River queue and `202` after the commit. Stop the worker, enqueue work, restart it and demonstrate completion on the product. | documented timeouts for every third-party call, capacity through configuration, River justification (§7.1) |
| ENG-RETRY | 2 | **observable progress**: a failing REAction is retried with growing delays (River), per-node checkpoints and idempotency keys exist (ENG-ASYNC needs them anyway for re-delivery) | policy in configuration, dead letter view and replay, per-connector idempotency notes, demonstration |
| SEC-CRYPTO | 2 | — (the encryption is written with the connections module, before real tokens are stored; not counted) | "before" dump and inventory of sensitive data, rotation, tamper test, log grep, security evidence note |
| SYS-BACKUP | 2 | — | backup container with `age` encryption, restore script, destroy-and-restore demonstration, stated worst-case loss |
| ENG-ADMIN | 2 | — | admin views, disable user and service, audit records (relies on the opaque sessions in §6.3) |
| SEC-GDPR | 2 | — | data inventory, export, deletion and revocation, retention job, backup policy (relies on SYS-BACKUP), security evidence note |
| ENG-TEMPLATES | 3 | — | file format and versioning policy, signature, import UI and error reporting |

The MVP targets evidence for 5 + 3 + 2 = 10 points (48%) if the four delivery targets and the ENG-ASYNC and ENG-RETRY demonstrations are met. ENG-ASYNC would bring the total to 8 if the four delivery targets are met. After the MVP, deliver SEC-CRYPTO before SYS-BACKUP so backups contain ciphertext for stored tokens, then SYS-BACKUP before SEC-GDPR so its retention policy can refer to the backup process. Complete ENG-RETRY alongside ENG-ASYNC and schedule ENG-ADMIN and ENG-TEMPLATES with their own acceptance evidence.

### Optional catalogue extensions

These features are suggestions, not commitments. We already have D = 21 against a minimum of 8, and the subject counts an unfinished feature for nothing. They are most useful as replacements if a selected feature turns out much harder than estimated.

| Feature | Cat. | Why it is cheap here | Remaining work |
| --- | --- | --- | --- |
| **SEC-AUTH** | 2 | The common base already has a single-use server-side `state`, PKCE on both clients and an exact redirect allow list (§6.3). | Rate limits on registration and login (`go-chi/httprate`, client IP from the header Caddy sets, `429` with `Retry-After`, no permanent lockout), limited attempts logged with address and time but never the password, two documented attack indicators, the same demonstrations on mobile (development build), and a security evidence note. |
| **ENG-EXT** | 2 | The connector registry and ports in §7.3 already describe a common interface; `about.json` is generated from the registry. HOWTOCONTRIBUTE is mandatory anyway. | Make sure the last connector's commit touches only its package and its registration; rehearse adding a trivial node during the defense. |
| **SEC-DEPS** | 1 | The CI already exists for SYS-RELEASE. | `govulncheck` (reports only vulnerabilities reachable from our code) on `server/`, `osv-scanner` or `npm audit` on `web/` and `mobile/`, Trivy on the images, a severity threshold, and accepted-findings records. |
| SEC-SSRF | 2 | Hooks and REActions can share an outbound HTTP policy. | Apply destination checks to connector traffic, including DNS resolution and redirects. |
| SYS-OBS | 3 | Run records already exist in the engine, and ENG-ADMIN would link to them. | Prometheus metrics, a provisioned Grafana dashboard (two more containers), web views. Not cheap. |
| AI-NODE / AI-REVIEW | 3 / 2 | PostgreSQL holds the execution state across restarts. | Add a provider interface and persist suspended runs for review. |
| SYS-K8S | 3 | The API and worker already deploy from the same image in separate roles. | Add Kubernetes manifests and shared rate-limit state if running multiple API replicas with rate limiting. |

SEC-DEPS and SEC-AUTH have the best value for the effort: SEC-DEPS reuses the CI, and most of SEC-AUTH is already common base work.
