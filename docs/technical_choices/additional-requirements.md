# AREA Additional Requirements and Delivery Plan

Written at the Plan milestone and updated at the MVP milestone on 2026-12-14.

## Selected catalogue features

The four-person team selected **11 features worth 21 points** across Engineering (11), Systems (6) and Security (4). The minimum for the final milestone is 8 points. A feature counts as complete when all its acceptance criteria are observable. The selection could be revised once at the MVP milestone: it is kept unchanged and is now frozen. [Architecture overview and sources](architecture-choice.md)

The owner is the assignee of the feature's issue on 2026-12-14.

| Feature | Points | Learning objective | Owner | Acceptance evidence | Target |
| --- | ---: | --- | --- | --- | --- |
| SYS-SECRETS | 1 | Secret lifecycle management | TomGatin ([#33](https://github.com/eliottraguin/Area/issues/33)) | Start from a fresh clone using `.env.example`, scan the full history with Gitleaks and verify that logs redact secrets. | MVP |
| ENG-ADR | 1 | Record architectural decisions from experiments | Dimitri-Collineau ([#35](https://github.com/eliottraguin/Area/issues/35)) | At least three substantive ADRs, including one about the workflow engine, covering alternatives and consequences. | MVP |
| SYS-HEALTH | 1 | Bounded health checks and diagnosis | TomGatin ([#34](https://github.com/eliottraguin/Area/issues/34)) | `/health` reports PostgreSQL, the authentication providers and the worker separately within one second, including when PostgreSQL is down. | MVP |
| SYS-RELEASE | 2 | Traceable releases and rollback | TomGatin ([#41](https://github.com/eliottraguin/Area/issues/41)) | Publish the API and web images by SHA, check `/version` and `/health`, roll back automatically on failure, and attach an installable APK to the release. | MVP |
| ENG-ASYNC | 3 | Durable asynchronous execution | Dimitri-Collineau ([#46](https://github.com/eliottraguin/Area/issues/46)) | Stop the worker, accept runs after commit, restart the worker and confirm the runs complete. Document capacity and timeouts. | MVP progress, final delivery |
| ENG-RETRY | 2 | Recovery and control of external effects | Dimitri-Collineau ([#47](https://github.com/eliottraguin/Area/issues/47)) | Force an error, measure retry delays, verify checkpoints and check for duplicate effects. Replay a run after attempts are exhausted. | MVP progress, final delivery |
| SEC-CRYPTO | 2 | Authenticated encryption and key rotation | unassigned ([#48](https://github.com/eliottraguin/Area/issues/48)) | Verify ciphertext in a database dump and confirm logs contain no tokens. Test key rotation and rejection of altered ciphertext. | Final |
| SYS-BACKUP | 2 | Encrypted backups and restoration | TomGatin ([#52](https://github.com/eliottraguin/Area/issues/52)) | Restore a dump stored outside the database container after test data loss. Verify the data and how restored jobs are handled. | Final |
| SEC-GDPR | 2 | Retention and consistent deletion | unassigned ([#55](https://github.com/eliottraguin/Area/issues/55)) | Export and delete an account. Verify access revocation, run data purging and the documented expiry of old backups. | Final |
| ENG-ADMIN | 2 | Role-based access, auditing and administration UI | unassigned ([#53](https://github.com/eliottraguin/Area/issues/53)) | Verify that a non-admin is refused, disable a user and a service, and verify an audit record that contains no tokens. | Final |
| ENG-TEMPLATES | 3 | Portability, format versioning and atomic imports | Dimitri-Collineau ([#54](https://github.com/eliottraguin/Area/issues/54)) | Export and reimport a template. Alter the file or remove a required subscription and verify that no partial workflow is created. | Final |

SEC-AUTH, SEC-DEPS, SEC-SSRF, ENG-EXT, SYS-OBS, AI-NODE, AI-REVIEW and SYS-K8S are optional extensions outside the 21-point selection.

## Progress at the MVP milestone

The MVP requires observable progress on at least 7 of the 21 points. Six features worth 10 points have something to observe. Two of them, worth 2 points, meet their criteria.

| Feature | Points | State on 2026-12-14 | What is missing |
| --- | ---: | --- | --- |
| ENG-ADR | 1 | Met: five accepted [records](../adr/), one on the workflow engine | Every member must be able to defend a rejected option |
| SYS-HEALTH | 1 | Met: [health checks](../guides/health.md), with failures injected in CI. The deployed server reports the Gmail and GitHub providers | No OIDC provider to report, since OIDC sign-in does not exist |
| SYS-SECRETS | 1 | In progress: full-history secret scan in CI, `.env.example`, secrets passed by environment | A search of every service log over a full workflow run |
| SYS-RELEASE | 2 | In progress: images tagged by commit, [automatic deployment with rollback](../guides/deployment.md), release workflow with APK | A demonstrated rollback, and a release recent enough to redeploy (`v0.1.0` cannot be) |
| ENG-ASYNC | 3 | In progress: separate worker, River queue, documented timeouts | Worker capacity set by configuration, and the outage test |
| ENG-RETRY | 2 | In progress: 4 attempts, checkpoints, reserved writes on GitHub and Slack | Configurable policy, a view of exhausted runs and their replay |

## Changes since the Plan milestone

The project started on 2026-11-23. Planned dates are the target dates of the project board; actual dates are merge dates.

| Work | Planned | Actual |
| --- | --- | --- |
| API contract and schema ([#21](https://github.com/eliottraguin/Area/issues/21), [#22](https://github.com/eliottraguin/Area/issues/22)) | 12-02 | 12-07 |
| Hook events and run jobs ([#29](https://github.com/eliottraguin/Area/issues/29)) | 12-07 | 12-09 |
| Delegated OAuth2 ([#32](https://github.com/eliottraguin/Area/issues/32)) | 12-07 | 12-10 |
| Engine and health ([#38](https://github.com/eliottraguin/Area/issues/38), [#34](https://github.com/eliottraguin/Area/issues/34)) | 12-09 | 12-11 |
| GitHub and Slack connectors ([#36](https://github.com/eliottraguin/Area/issues/36), [#37](https://github.com/eliottraguin/Area/issues/37)) | 12-09 | 12-13 and 12-14 |
| Web accounts and subscriptions ([#39](https://github.com/eliottraguin/Area/issues/39)) | 12-09 | 12-14, without OIDC |
| Automated deployment ([#41](https://github.com/eliottraguin/Area/issues/41)) | 12-14 | 12-14 |
| Web workflow editor ([#40](https://github.com/eliottraguin/Area/issues/40)) | 12-09 | in review |
| OIDC sign-in ([#31](https://github.com/eliottraguin/Area/issues/31)) | 12-07 | not started |
| Secret proof ([#33](https://github.com/eliottraguin/Area/issues/33)) | 12-09 | open |
| Real end-to-end run ([#73](https://github.com/eliottraguin/Area/issues/73), [#42](https://github.com/eliottraguin/Area/issues/42)) | 12-09 | open |
| Android sign-in and monitoring ([#43](https://github.com/eliottraguin/Area/issues/43)) | 12-14 | open |

| What changed | Why | Cost |
| --- | --- | --- |
| The idempotency key is not sent to GitHub or Slack. AREA reserves each write in PostgreSQL and stops on an uncertain outcome. | These two writes are not safe to repeat after a lost response. | A user has to check the provider by hand in that case, and ENG-RETRY still needs a replay. |
| Grants are encrypted from the first connector, not after the MVP. | No token had to be stored in clear while SEC-CRYPTO was pending. | Less left for SEC-CRYPTO: key rotation, tamper demonstration and evidence. |
| Deployment is done with Compose and our own scripts, as planned, on one OVH VPS. | It stays within Docker Compose. | We maintain the rollback ourselves. |
| The demonstrable workflow is created through the API, not the web editor. | The editor was still in review at the milestone. | The MVP demonstration is longer to run, and the web client is behind the server. |
| Android did not go beyond the version and catalogue screens. | Its work was scheduled after the web and server flow. | Sign-in, server address, workflow list and history all remain for the final milestone. |

Remaining work before the final milestone, besides the open features: OIDC sign-in, the Android client, the web editor, two more services and five more Actions and REActions, a second component for Gmail and Slack, a trigger for GitHub `issue.opened`, and workflow deletion.

## Integration and delivery

The monorepo contains `server/`, `web/`, `mobile/`, shared packages, `deploy/` and `docs/`. A contract change can ship alongside both clients. The GitHub Actions pipeline runs lint, tests, contract checks, builds and secret scanning on each contribution. On `main`, publish `area-server` and `area-web` to GHCR by commit SHA. The VPS pulls the images, applies migrations and checks version and health. The deployment script restores the previous images if the checks fail ([deployment guide](../guides/deployment.md)). Each release links the images and changelog and includes the Expo/Gradle APK. [Backend and API contract](backend-choice.md) · [Frontend and APK](frontend-choice.md) · [Deployment alternatives](#78-edge-and-deployment-on-the-vps)

## Implementation schedule

The final product requires at least **five services**, with at least half requiring OAuth2 authorisation, and **ten Actions and REActions in total**. The workflow engine must support a meaningful workflow with at least four reaction nodes.

| When | Verifiable outcome | Area | Dependencies |
| --- | --- | --- | --- |
| After MVP | Deliver SEC-CRYPTO before SYS-BACKUP, then align restore and retention with SEC-GDPR. | Persistence | Connections module, schema, key rotation and restore environment. |
| After MVP | Complete the common flows, connector catalogue, ENG-ASYNC, ENG-RETRY, ENG-ADMIN and ENG-TEMPLATES. | Backend and Frontend | Execution model, access rules, contracts and test accounts. |
| Final | Verify the common features and all 11 selected features. Complete the accessibility audit for both clients, README, HOWTOCONTRIBUTE, updated plan and post-mortem. | Team | Tests, installable release and acceptance evidence. |

## Project tracking and architecture records

The team works in Kanban on a GitHub project board, one issue per task ([project management](../project-management.md)). Architecture decisions are recorded in [`docs/adr/`](../adr/).

## Appendix: Detailed acceptance criteria and deployment decisions

This appendix is the design as written at the Plan milestone. Where the product differs, [the changes above](#changes-since-the-plan-milestone) prevail.

The acceptance criteria below weigh the most on the architecture:

| Feature | Milestone | Criterion that shapes the architecture |
| --- | --- | --- |
| SYS-HEALTH | MVP | The health endpoint reports separately "the database, the third party authentication providers and **whatever runs the hooks**", within one second. |
| SYS-RELEASE | MVP | Server and web images are built once per commit, tagged and pushed to a registry. A failed post-deployment check **rolls back without human action**. The release carries the installable APK. |
| SYS-SECRETS | MVP | Secrets reach containers "through the environment or an orchestrator secret mechanism, never through committed files or **baked images**". A fresh clone configured from `.env.example` starts a running product. No secret appears in **any service log**. |
| ENG-ADR | MVP | At least three records, one about the workflow engine; Document how the product would work under a rejected option. |
| ENG-ASYNC | Final | "A worker **separate from the application server** can be stopped, work queued, then restarted without losing that work." "An **existing** broker or job queue carries pending work." Capacity is configuration. |
| SYS-BACKUP | Final | Backups are "stored outside the database container". Verify recovery after deleting test data. |
| SEC-GDPR | Final | Account deletion leaves no personal data "beyond what is documented" and revokes delegated tokens. Execution-record retention is enforced. |
| ENG-ADMIN | Final | A disabled user can no longer authenticate. AREA depending on a disabled service stop triggering. Administrative actions are audited. |
| ENG-TEMPLATES | Final | When an import fails because a subscription is missing or the file was tampered with, "**nothing is created**". |
| ENG-RETRY | Final | Bounded retries with growing delays that "do not require a broker" and "never require ENG-ASYNC". No duplicate side effect during a retry. Exhausted work goes to a **dead letter store**, from which an operator can replay a run once the cause is removed. The policy is configuration. |
| SEC-CRYPTO | Final | Third-party tokens are encrypted with an **authenticated cipher**; the key lives "outside the source, the repository and the database". Key rotation is documented. A token altered by one byte is detected and refused. |

## 6. Impact on each feature

The "A2 design" column describes what we will build. The "A4 cost" column describes what microservices would add. Features delivered at the MVP come first; the others follow, and the design already accounts for them.

### 6.1 Delivered at the MVP

| Feature | A2 design (retained) | A4 additional cost |
| --- | --- | --- |
| **SYS-HEALTH** (1) | `GET /health` on `api` runs its checks in parallel, each with an 800 ms timeout: PostgreSQL (`Ping`), OIDC providers (discovery document, cached), and "whatever runs the hooks" (the worker writes a heartbeat row every 5 s; one older than 15 s means it is down). No connection string or stack trace appears in the answer. | The health endpoint must fan out to N services, the timeouts add up, and more dependencies must be listed. |
| **SYS-RELEASE** (2) | Exactly the two images the criterion names: `area-server` (both roles) and `area-web`, tagged with the commit SHA on GHCR. `GET /version` reports the version and commit embedded in the binary at build time, so operators can match the running product to a release. The deployment pulls by tag, never builds on the target, runs migrations, then runs the post-deployment check (`/version` returns the expected commit and `/health` is green; the subject says this check "never requires" SYS-HEALTH, which does not forbid using it since we have it). On failure it redeploys the previous tag. Migrations follow expand then contract, so the previous image still works with the new schema. The APK is built in CI by a dedicated container (`expo prebuild --platform android`, then `./gradlew assembleRelease`, keystore injected at build time only) and attached to the release. | N images, a version matrix, coordinated rollback, or a compatibility guarantee for every inter-service API. |
| **SYS-SECRETS** (1) | Set up in week 1, before any credential exists. One `.env.example` lists every variable with a description and a harmless placeholder (Compose needs it anyway). The server reads its configuration from the environment only, and refuses to start if a required variable is missing. Each Compose service receives only the variables of its role. The `Dockerfile`s copy no `.env` file (`.dockerignore`), and the APK keystore is injected at build time only, so no image or release asset carries a secret. Log redaction lives in one shared `slog` handler (`ReplaceAttr`, plus `LogValuer` on secret types; slices of secrets must be wrapped in a dedicated type, since `LogValuer` is not applied to raw slice elements). `gitleaks` runs as a pre-commit hook and on the full history in CI from the first commit. The demonstration is a fresh clone started from `.env.example`, then a grep for known secret values in the logs of a full run. | More secrets (one database password per service, inter-service keys), N configurations to keep in sync, N logs to grep. |
| **ENG-ADR** (1) | See the ADR topics in the Plan above. Fewer components means fewer but more substantial records. | More decisions to record (gateway, discovery, inter-service authentication, sagas). |

### 6.2 Delivered by the final milestone

| Feature | A2 design (retained) | A4 additional cost |
| --- | --- | --- |
| **ENG-ASYNC** (3) | `POST` answers `202` once the run and its River job are committed. The `worker` executes, with `WORKER_CONCURRENCY`, `JobTimeout` and per-connector HTTP timeouts. POC: worker killed, 200 runs queued, 0 lost. River is an existing job queue, which satisfies "an existing broker or job queue". **With A2, most of this feature is delivered by the architecture itself.** | Satisfied too, but the broker must also be operated, backed up and health-checked. |
| **ENG-RETRY** (2) | River retries a failed job a bounded number of times with growing delays: `MaxAttempts` and a `NextRetry` policy built from configuration (`RETRY_MAX_ATTEMPTS`, `RETRY_BASE_DELAY`), stated in the documentation before running the failure test. A retry resumes after the last checkpointed node, so finished nodes are never executed again. Each side-effecting REAction carries an idempotency key `run_id:node_id`, sent to the provider when its API accepts one and recorded with the checkpoint otherwise; the remaining window (crash between the third-party call and the checkpoint) is documented per connector. After the last attempt the job is `discarded` (River's dead letter state) and the run is marked failed with its last error; a view lists these runs and "replay" calls `JobRetry`. River lives in PostgreSQL, so retries need no broker and also work with both roles in one process (`area all`), as the criterion requires. The planned workflow-engine ADR records how retry, persistence and idempotence depend on each other. | A retry policy and a dead letter queue per consumer in the broker, and idempotency keys that must survive every hop between services. |
| **SEC-CRYPTO** (2) | Only the connections module reads or writes tokens. It encrypts them with AES-256-GCM (Go standard library), a random nonce per encryption, and the connection and user IDs as associated data, so a ciphertext copied onto another row is refused. Each value is stored as `key_id ‖ nonce ‖ ciphertext`. The key comes from the environment (SYS-SECRETS), never from the repository or the database; `api` and `worker` receive it, the `backup` container does not, so dumps only hold ciphertext (which also answers SYS-BACKUP's token criterion). Rotation: `TOKEN_KEYS` holds several keys and `TOKEN_KEY_ACTIVE` names the one used for new writes; a River job re-encrypts the old rows, and the old key is removed once none use it. A failed authentication tag marks the connection as broken and asks the user to reconnect, with no fallback. Tokens use the secret type of SYS-SECRETS, so they never reach the logs. | Better isolation (only the connections service holds the key), but every service that needs a token calls it over the network. |
| **SYS-BACKUP** (2) | A `backup` container runs `pg_dump -Fc` on a schedule, encrypts the dump with `age`, and writes it to a host directory outside the database container. Each dump is checked (`pg_restore -f /dev/null`) to catch truncated archives. One script restores it. The dump also contains the queue: pending jobs come back on restore, which is safe because nodes are idempotent. The worst-case data loss equals the schedule interval. | N dumps not consistent with each other, plus the broker state; restoring one service can resurrect references that other services have deleted. |
| **SEC-GDPR** (2) | Export: the privacy module reads every table through the other modules' ports and writes one JSON file. Deletion: one transaction with `ON DELETE CASCADE` (POC: 0 partial users), plus a River job **inserted in the same transaction** that revokes third-party tokens (RFC 7009 where the provider supports it; local destruction otherwise, documented per provider) and retries if the provider is down. Retention: a River periodic job deletes runs older than N days. Backups: deleted data disappears when the backup rotates (stated delay = backup retention). | A saga across 5 or more services; the POC shows partial deletion without an outbox, and the outbox has to be written for every service. |
| **ENG-ADMIN** (2) | An admin module in the same API with a role middleware. Sessions are opaque and stored in the database, so disabling a user deletes their sessions and takes effect immediately (a long-lived stateless JWT would stay valid). Disabling a service sets a flag that the hooks and the engine read from the same database, so it also takes effect immediately. Admin DTOs never include tokens, and only the connections module can decrypt them. The audit row is inserted in the same transaction as the change, so no change can exist without its audit. | The "disabled" state must be propagated to every service (events plus local caches), and audit consistency must be maintained across services. |
| **ENG-TEMPLATES** (3) | Export: a versioned JSON file (`schema_version`) signed with HMAC-SHA256 (server key), with no credentials. Import: the workflows module validates the structure against a JSON Schema, then asks the catalog port (do the node types and keys exist?) and the connections port (is each service subscribed? if not, its name is reported). Everything happens in one transaction, so nothing is created on any error. | A distributed transaction across workflows, connections and catalog, with compensation to guarantee "nothing is created". |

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

### Optional catalogue extensions

These features are suggestions, not commitments. We already have D = 21 against a minimum of 8, and the subject counts an unfinished feature for nothing. They are most useful as replacements if a selected feature turns out much harder than estimated.

| Feature | Cat. | Why it is cheap here | Remaining work |
| --- | --- | --- | --- |
| **SEC-AUTH** | 2 | The common base already has a single-use server-side `state`, PKCE on both clients and an exact redirect allow list (see the [backend design](backend-choice.md)). | Rate limits on registration and login (`go-chi/httprate`, client IP from the header Caddy sets, `429` with `Retry-After`, no permanent lockout), limited attempts logged with address and time but never the password, two documented attack indicators, the same demonstrations on mobile (development build), and a security evidence note. |
| **ENG-EXT** | 2 | The connector registry and ports in the [backend design](backend-choice.md#73-internal-structure-modules-and-ports) already describe a common interface; `about.json` is generated from the registry. HOWTOCONTRIBUTE is mandatory anyway. | Make sure the last connector's commit touches only its package and its registration; Verify the extension process by adding a minimal node. |
| **SEC-DEPS** | 1 | The CI already exists for SYS-RELEASE. | `govulncheck` (reports only vulnerabilities reachable from our code) on `server/`, `osv-scanner` or `npm audit` on `web/` and `mobile/`, Trivy on the images, a severity threshold, and accepted-findings records. |
| SEC-SSRF | 2 | Hooks and REActions can share an outbound HTTP policy. | Apply destination checks to connector traffic, including DNS resolution and redirects. |
| SYS-OBS | 3 | Run records already exist in the engine, and ENG-ADMIN would link to them. | Prometheus metrics, a provisioned Grafana dashboard (two more containers), web views. Not cheap. |
| AI-NODE / AI-REVIEW | 3 / 2 | PostgreSQL holds the execution state across restarts. | Add a provider interface and persist suspended runs for review. |
| SYS-K8S | 3 | The API and worker already deploy from the same image in separate roles. | Add Kubernetes manifests and shared rate-limit state if running multiple API replicas with rate limiting. |

SEC-DEPS and SEC-AUTH have the best value for the effort: SEC-DEPS reuses the CI, and most of SEC-AUTH is already common base work.
