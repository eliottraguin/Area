# AREA Backend Technology Selection

**Decision.** Use Go, Chi v5 and `net/http` in a modular monolith. One binary and one server image provide the `api` and `worker` roles, which run as separate processes. A one-shot `migrate` role prepares PostgreSQL. River runs hooks and workflows in the background.

## Language and HTTP router

Both clients share the API. The criteria are the ability to expose and test the contract, dependency maintenance, OIDC and connector security, and the time needed to learn the stack.

| Language | Exploratory result | Trade-off for AREA |
| --- | --- | --- |
| Go | `net/http`, 12 minutes to the first expected response | A new technology for the team, a standard-library implementation of the initial route, a deployable binary, and primitives for concurrency and timeouts. |
| Rust | Axum and Tokio, 20 minutes | A viable learning option, with more time spent setting up the server in the spike. |
| TypeScript | Express on Node.js, 5 minutes | The quickest start because the team already knew the language, with less opportunity to learn a new server-side language. |

The three 25-minute spikes shared a target of listening on `PORT=8080` and responding to `GET /ping`. The Go spike confirms the response and port configuration. Its handler accepts other HTTP methods, and the spike does not cover OIDC or connectors. [Go ADR and reproduction instructions](../adr/0001-backend-language.md) · [Spike comparison](../spikes/DISTANCE.md) · [Go source](../spikes/Go/server.go)

| HTTP stack | Median time in the JSON prototype | Trade-off |
| --- | ---: | --- |
| `net/http` | 45,790 ns/request | Few dependencies. The project would define how to compose its API routes and middleware. |
| Chi v5 | 48,083 ns/request | Route groups and standard middleware. Selected to organise routes and apply access controls. |
| Chi + Huma v2 | 48,600 ns/request | Code-first alternative tested in the prototype. Generates the contract from Go operations. |
| Gin | 47,480 ns/request | Provides its own routing conventions and request context. |
| Fiber | 38,228 ns/request | Fastest in this test. Middleware integration would require checking compatibility with `net/http` interfaces. |

The benchmark reports the median of five trials per stack. It measures the full round trip for a minimal JSON response over an HTTP/1.1 loopback connection, before adding database access, OAuth and external service calls. The benchmark report selected Chi with Huma. The current stack decision selects Chi with `net/http`, proposes a versioned `openapi.yaml` and leaves code generation open. [Benchmark and results, commit 16909f39](https://github.com/eliottraguin/Area/blob/16909f392679622e6f64e264def62c28b16ab94c/docs/adr/0001-backend-language.md#local-json-endpoint-benchmark)

Go handlers decode JSON, validate inputs, enforce access controls and encode responses. The API serves an OpenAPI description and browsable documentation. Mount routes on Chi in `httptest` and verify successful and error responses with `kin-openapi`, including status, content type and body. Run `oasdiff` on pull requests to catch breaking contract changes. Include a deliberate mismatch to verify the contract check fails.

## Architecture, execution and security

Hooks run while clients are closed. The modular monolith isolates domains behind ports and keeps deployment manageable on one VPS. An in-memory queue can lose accepted work after a crash. An external broker requires coordination between database writes and message publication. Microservices isolate processes further and add work to keep cross-service operations consistent. Temporal remains an option if recovery requirements outgrow the current design.

Hooks poll or receive webhooks depending on the provider. Persist the event, run and River job in one transaction using `InsertTx`. Return `202` after the commit. Jobs can be redelivered. The worker records checkpoints for completed nodes, and external effects rely on the idempotency guarantees available from each connector. Validate workflow structure and references to declared keys before saving. The engine substitutes data without evaluating user code.

Local or OIDC sign-in creates an opaque session checked on the server. OAuth2 grants authorise third-party integrations. Redirect flows use single-use `state`, an exact redirect allowlist, PKCE as required by the flow, and minimal permissions. Connector calls have bounded timeouts. Keep secrets out of logs, API responses and job arguments. The candidate libraries are `golang.org/x/oauth2` and `coreos/go-oidc`.

## Prototype results

In the architecture prototype, stopping the River worker left **200 new requests queued and zero runs lost** across the five reported trials. The in-memory queue lost **195.4 accepted runs on average**. River and NATS can redeliver jobs. The prototype simulates reactions, so the product must still verify duplicate-effect handling for each provider. [Prototype code and configuration](../../benchmarks/architecture) · [Detailed results](#9-practical-evidence-poc)

River keeps the business update and job insertion in one transaction. The API and worker both depend on PostgreSQL. Revisit the queue choice if lag grows persistently under real load. [Persistence choice](persistence_choice.md) · [Additional requirements](additional-requirements.md)

## Appendix: Architecture comparison and prototype

The appendix retains the original section numbers for cross-references.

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
| C10 | Decision documentation | 1 | The team needs a clear record of the decision, trade-offs and alternatives for future changes. |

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
| C10 Decision documentation | 1 | 2 | **4** | 4 | 4 | 3 | 4 | 3 | 4 |
| **Weighted total (/115)** | | 76 (66%), **eliminated by C1** | **100 (87%)** | 85 (74%) | 61 (53%) | 81 (70%) | 60 (52%) | 53 (46%) | 83 (72%) |

The scores are the team's judgment. The POC in §9 informs the scores for C1, C2 and C3 for A1, A2, A3 and A4. A1 is eliminated whatever its total, because it cannot satisfy ENG-ASYNC, which is in our selection.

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

Decision: **River**. A broker brings throughput we do not need at AREA's volume, plus a dual write we would have to compensate. Temporal is the strongest alternative for resilience, but it costs a server, a new programming model, and history storage that holds payloads. We keep it as a condition for review below.

### 7.2 Process roles

| Role | Content | Replicas | Exposed |
| --- | --- | --- | --- |
| `api` | REST API, OpenAPI, OAuth and OIDC callbacks, webhooks, admin, health | 1 (more possible: no state outside PostgreSQL) | yes, behind Caddy |
| `worker` | River client: workflow runs, polling jobs, token revocation, retention, refresh | 1 to N (`WORKER_CONCURRENCY` per replica) | no |
| `migrate` | one-shot `area migrate up` before `api` and `worker` (`depends_on: condition: service_completed_successfully`) | job | no |

We do not need a separate scheduler: River periodic jobs only run on the elected leader, so there is never a double schedule, even with several workers.

The same binary also accepts `area all`, which runs both roles in one process. It is convenient for local development and tests; the Compose stack always runs `api` and `worker` as separate containers from the MVP on, as required for ENG-ASYNC.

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

## 8. Options rejected, for this project

- **A1, single-process monolith.** It fails ENG-ASYNC by construction: there is no separate worker. It also loses accepted work on a crash: in the POC, killing the only process lost 195 accepted runs on average, and 200 requests were refused during the outage. It stays the shape of our local runs and tests (`area all`, both roles in one process, but still on the durable River queue).
- **A3, modular monolith with a broker.** Every guarantee we need already exists in A2 without an extra container. The broker would add a dual write, a component to back up and health-check, and state that `pg_dump` does not capture. In the POC, NATS did not lose anything, but it delivered nothing for about 5 s after the restart, until `AckWait` released the messages held by the dead worker.
- **A4, microservices.** Their benefits (independent deployment and scaling, team autonomy) require teams and load we do not have. Their cost falls exactly on our features: releases need coordination (SYS-RELEASE), GDPR deletion, template import and admin disable all become distributed transactions, and backups become inconsistent. At four people, the infrastructure would eat the time of the business logic. Fowler: "don't even consider microservices unless you have a system that's too complex to manage as a monolith" ([MicroservicePremium](https://martinfowler.com/bliki/MicroservicePremium.html), [MonolithFirst](https://martinfowler.com/bliki/MonolithFirst.html)).
- **A5, service-based.** It keeps the shared database, so transactions still work, but it splits the codebase and multiplies images and pipelines, and gains nothing over A2, whose roles already give the same runtime split from one image.
- **A6, event sourcing.** Immutable events conflict with SEC-GDPR (deleting personal data from an append-only log needs crypto-shredding), and projections add eventual consistency to every screen. We keep the useful part: execution records are append-only.
- **A7, serverless.** Hooks need long-lived schedulers. Running FaaS on a VPS means operating OpenFaaS or faasd ourselves, and cold starts and per-function packaging bring nothing at our scale.
- **A8, Temporal.** It is the best option for resilience, but it adds a server, a UI and a database schema to operate, and its deterministic workflow model is hard to learn. Payloads (third-party data, possibly tokens) are stored in its history, which concerns SEC-GDPR and SYS-SECRETS unless we encrypt them with a data converter. The user-defined workflow model would also have to be interpreted by one generic Temporal workflow. We keep it as the reference if reliability becomes the dominant problem (see the conditions for review below).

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

### Accepted consequences

- PostgreSQL is a single point of failure for the API, the worker and the queue. SYS-HEALTH must report it, and SYS-BACKUP must restore it.
- **Re-deliveries are normal.** After a worker crash, a run can be executed twice (POC A: 32 node side effects replayed with River, 4 to 22 with NATS). REActions must therefore be idempotent: an idempotency key when the third party supports it, and a per-node checkpoint so the engine resumes after the last finished node.
- Resuming a run that was interrupted mid-execution takes up to `RescueStuckJobsAfter` plus 30 s (River's rescuer interval). Runs that were only queued resume immediately (POC A: 0.11 s; 12.8 to 18.5 s for the interrupted ones). This delay must be stated in the failure semantics documentation.
- Module boundaries are only conventions unless the linter enforces them. Setting up `depguard` is part of the MVP.
- Migrations must stay backward compatible (expand, then contract), otherwise the automatic rollback of SYS-RELEASE restarts an old image on a new schema.

### Conditions for review

- If runs per minute exceed what PostgreSQL absorbs as a queue (measured through River's queue lag), we move to A3 with an outbox.
- If retries, timeouts and resumption become most of the engine's code, we prototype A8 (Temporal) as a replacement for the engine.
- If a module needs a different language, scaling or release cycle (for example an AI node), we extract it as a service behind its existing port.

### What the product would look like under a rejected option (ENG-ADR)

- **Under A4:** a gateway in front of 8 services, a broker, 8 databases, 8 pipelines. Account deletion becomes an event `UserDeleted` consumed by every service through an outbox, so the export would be assembled by calling every service. The MVP would probably contain the infrastructure and one workflow.
- **Under A8:** a generic Temporal workflow interprets our workflow model, and each REAction is an activity with its retry policy. ENG-ASYNC and ENG-RETRY come almost for free. Temporal's history must be encrypted and purged for SEC-GDPR, and SYS-BACKUP covers a second schema.
