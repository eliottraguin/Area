# AREA Additional Requirements and Delivery Plan

Written at the Plan milestone and updated at the MVP milestone on 2026-12-14.

## Selected catalogue features

The four-person team selected **16 features worth 32 points** across Engineering (11), Systems (9), Artificial intelligence (7) and Security (5). The minimum for the final milestone is 8 points. A feature counts as complete when all its acceptance criteria are observable. The Plan selected 11 features worth 21 points; the team used its one revision at the MVP milestone to add five features worth 11 points ([revision of the selection](#revision-of-the-selection-at-the-mvp-milestone)). The selection is now frozen. [Architecture overview and sources](architecture-choice.md)

Owners are the ones the team agreed on for the final milestone on 2026-12-14.

| Feature | Points | Learning objective | Owner | Acceptance evidence | Target |
| --- | ---: | --- | --- | --- | --- |
| SYS-SECRETS | 1 | Secret lifecycle management | TomGatin ([#33](https://github.com/eliottraguin/Area/issues/33)) | Start from a fresh clone using `.env.example`, scan the full history with Gitleaks and verify that logs redact secrets. | MVP |
| ENG-ADR | 1 | Record architectural decisions from experiments | Dimitri-Collineau ([#35](https://github.com/eliottraguin/Area/issues/35)) | At least three substantive ADRs, including one about the workflow engine, covering alternatives and consequences. | MVP |
| SYS-HEALTH | 1 | Bounded health checks and diagnosis | TomGatin ([#34](https://github.com/eliottraguin/Area/issues/34)) | `/health` reports PostgreSQL, the authentication providers and the worker separately within one second, including when PostgreSQL is down. | MVP |
| SYS-RELEASE | 2 | Traceable releases and rollback | TomGatin ([#41](https://github.com/eliottraguin/Area/issues/41)) | Publish the API and web images by SHA, check `/version` and `/health`, roll back automatically on failure, and attach an installable APK to the release. | MVP |
| ENG-ASYNC | 3 | Durable asynchronous execution | Dimitri-Collineau ([#46](https://github.com/eliottraguin/Area/issues/46)) | Stop the worker, accept runs after commit, restart the worker and confirm the runs complete. Document capacity and timeouts. | MVP progress, final delivery |
| ENG-RETRY | 2 | Recovery and control of external effects | Alexis-Clemot ([#47](https://github.com/eliottraguin/Area/issues/47)) | Force an error, measure retry delays, verify checkpoints and check for duplicate effects. Replay a run after attempts are exhausted. | MVP progress, final delivery |
| SEC-DEPS | 1 | Visible and actionable dependency vulnerabilities | TomGatin ([#112](https://github.com/eliottraguin/Area/issues/112)) | Show a contribution blocked by a known vulnerable dependency, open the current report and explain its most severe finding. | Added at MVP, final delivery |
| SEC-CRYPTO | 2 | Authenticated encryption and key rotation | eliottraguin ([#48](https://github.com/eliottraguin/Area/issues/48)) | Verify ciphertext in a database dump and confirm logs contain no tokens. Test key rotation and rejection of altered ciphertext. | Final |
| SYS-BACKUP | 2 | Encrypted backups and restoration | TomGatin ([#52](https://github.com/eliottraguin/Area/issues/52)) | Restore a dump stored outside the database container after test data loss. Verify the data and how restored jobs are handled. | Final |
| SEC-GDPR | 2 | Retention and consistent deletion | Alexis-Clemot ([#55](https://github.com/eliottraguin/Area/issues/55)) | Export and delete an account. Verify access revocation, run data purging and the documented expiry of old backups. | Final |
| ENG-ADMIN | 2 | Role-based access, auditing and administration UI | Alexis-Clemot ([#53](https://github.com/eliottraguin/Area/issues/53)) | Verify that a non-admin is refused, disable a user and a service, and verify an audit record that contains no tokens. Open a run from the administration area through its SYS-OBS record. | Final |
| ENG-TEMPLATES | 3 | Portability, format versioning and atomic imports | Dimitri-Collineau ([#54](https://github.com/eliottraguin/Area/issues/54)) | Export and reimport a template. Alter the file or remove a required subscription and verify that no partial workflow is created. | Final |
| SYS-OBS | 3 | Execution records, metrics and dashboards | TomGatin ([#113](https://github.com/eliottraguin/Area/issues/113)) | Inspect one run node by node, fail to edit a finished run, scrape the metrics, open the provisioned dashboard and find the AREA that fails most from the web client. | Added at MVP, final delivery |
| AI-NODE | 3 | Provider-independent model use with bounded cost | Dimitri-Collineau ([#114](https://github.com/eliottraguin/Area/issues/114)) | Run the same workflow twice offline and compare, preview a request without sending it, serve repeated work from cache and reach each cost limit. | Added at MVP, final delivery |
| AI-REVIEW | 2 | Durable human approval inside a workflow | Dimitri-Collineau ([#115](https://github.com/eliottraguin/Area/issues/115)) | Restart the API with a pending review, then approve an edited value, reject, and let a one-minute review expire, in separate runs. | Added at MVP, final delivery |
| AI-MULTIMODAL | 2 | Non-text payloads in the workflow data model | eliottraguin ([#116](https://github.com/eliottraguin/Area/issues/116)) | Extract text from an image twice offline and compare, consume it in a later node, and refuse an oversized and an unsupported file. | Added at MVP, final delivery |

SEC-AUTH, SEC-SSRF, SEC-THREAT, ENG-EXT, SYS-K8S, AI-EVAL, AI-GUARD and AI-PROMPT are not selected.

## Revision of the selection at the MVP milestone

The subject allows one revision of the selection, at the MVP milestone. The team used it on 2026-12-14 to **add** SEC-DEPS, SYS-OBS, AI-NODE, AI-REVIEW and AI-MULTIMODAL. No feature was removed.

| Added feature | Points | Evidence behind the change | Cost and consequences |
| --- | ---: | --- | --- |
| SEC-DEPS | 1 | The [dependency scanning policy](../security/dependency-scanning.md) describes the CI checks. The Go and JavaScript dependency jobs passed in [CI run 49278337326](https://github.com/eliottraguin/Area/actions/runs/49278337326), providing observable progress. Demonstrating the blocking rules remains part of [#112](https://github.com/eliottraguin/Area/issues/112). | Small: write the security evidence note and keep the accepted-findings table current. |
| SYS-OBS | 3 | The engine already persists each run and the output of each node (`runs`, `run_checkpoints`). ENG-ADMIN, ENG-RETRY and AI-REVIEW all need someone to read a run after it happened; today that requires the database. | Two more containers (Prometheus, Grafana), a metrics endpoint and a web statistics view. Node inputs must be added to the records, and finished runs must become immutable. Its record retention is the one SEC-GDPR enforces. |
| AI-NODE | 3 | The MVP workflow turns a Gmail bug report into a GitHub issue and a Slack message ([MVP workflow](../workflow/bug-report-mvp.md)). The text it copies is the raw email; a summary and a draft reply are the improvement the use case asks for. | A provider interface with a deterministic implementation, a result cache, a dry run, quotas and a real provider key managed as a secret (SYS-SECRETS). |
| AI-REVIEW | 2 | A drafted reply should not reach a reporter unchecked. The checkpoints that ENG-RETRY uses to resume a run are also what a suspended run needs to resume after approval. | New run states (waiting, rejected, expired), a review table, a scheduled expiry job, a web review page and a read-only list on Android, which is the least advanced client. |
| AI-MULTIMODAL | 2 | Bug reports often carry a screenshot of the error, which the MVP workflow ignores. | The Gmail trigger must expose attachments; the data model must say how binary payloads are carried; size, duration and format limits. A shared deterministic implementation is proposed; [#116](https://github.com/eliottraguin/Area/issues/116) requires offline processing independently of AI-NODE. |

Why add rather than swap: every feature of the Plan already has an owner and an issue, and none proved much harder than estimated at the MVP. The added features reuse what the MVP built (the CI, the run checkpoints, the MVP workflow) instead of opening new areas of the product. The team also wanted to cover the Artificial intelligence domain, which the Plan selection left out.

What it costs:

- **Volume.** 30 of the 32 points remain to complete between 2026-12-15 and the last feature target date, 2027-01-11 ([schedule](#implementation-schedule)), against 19 with the Plan selection. An unfinished feature counts for nothing: the order below protects the features others depend on first.
- **Load per member.** The remaining points are uneven: Dimitri-Collineau holds 11, TomGatin 9, Alexis-Clemot 6 and eliottraguin 4. eliottraguin also carries the six connector issues needed for the common base (Trello, Google Drive, Google Calendar and the new Gmail, GitHub and Slack components) and OIDC sign-in. The weekly meeting checks this balance and moves work before a member falls behind.
- **New dependencies between features.** ENG-ADMIN must link to SYS-OBS records instead of showing its own copy of the runs. AI-REVIEW resumes runs through the checkpoints of ENG-RETRY. AI-NODE and AI-MULTIMODAL may share an interface, while AI-MULTIMODAL must also run independently of AI-NODE ([#116](https://github.com/eliottraguin/Area/issues/116)). SYS-OBS records fall under the retention and deletion rules of SEC-GDPR, and their history must survive the backups of SYS-BACKUP.
- **Common base first.** The added features do not replace the open common base work (OIDC, the Android client, the web editor, the remaining services). If the schedule slips, that work comes first, because the product is evaluated on the less complete client.

## Progress at the MVP milestone

The MVP requires observable progress on at least one third of the selected points: 7 of the 21 points of the Plan selection, or 11 of the 32 points of the revised one. The [#109 proposal](https://github.com/eliottraguin/Area/pull/109) reported observable progress across six features worth 10 points and considered ENG-ADR and SYS-HEALTH complete (2 points). The successful Go and JavaScript dependency scans below provide progress on SEC-DEPS (1 point), bringing the reported coverage to 11 points. Coverage counts the catalogue value of features with some evidence; it does not mean 11 points of features are complete. The completion assessments and all remaining criteria still need their own evidence.

| Feature | Points | State on 2026-12-14 | What is missing |
| --- | ---: | --- | --- |
| ENG-ADR | 1 | Reported met in #109: five accepted [records](../adr/), one on the workflow engine | Every member must be able to defend a rejected option |
| SYS-HEALTH | 1 | Reported met in #109: [health checks](../guides/health.md), with failures injected in CI. The deployed server reports the Gmail and GitHub providers | No OIDC provider to report, since OIDC sign-in does not exist |
| SYS-SECRETS | 1 | In progress: full-history secret scan in CI, `.env.example`, secrets passed by environment | A search of every service log over a full workflow run |
| SYS-RELEASE | 2 | In progress: images tagged by commit, [automatic deployment with rollback](../guides/deployment.md), release workflow with APK | A demonstrated rollback, and a release recent enough to redeploy (`v0.1.0` cannot be) |
| ENG-ASYNC | 3 | In progress: separate worker, River queue, documented timeouts | Worker capacity set by configuration, and the outage test |
| ENG-RETRY | 2 | In progress: 4 attempts, checkpoints, reserved writes on GitHub and Slack | Configurable policy, a view of exhausted runs and their replay |
| SEC-DEPS | 1 | In progress: Go `govulncheck` and JavaScript `pnpm audit` passed in [CI run 49278337326](https://github.com/eliottraguin/Area/actions/runs/49278337326); [the policy](../security/dependency-scanning.md) documents the thresholds. The overall run failed on the generated contract check. | [#112](https://github.com/eliottraguin/Area/issues/112) tracks proof that reachable Go and high or critical JavaScript findings block contributions, the current report, accepted findings and the security evidence note. A passing scan alone does not demonstrate blocking. |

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
| Web workflow editor ([#40](https://github.com/eliottraguin/Area/issues/40)) | 12-09 | Closed; see the issue for acceptance evidence |
| OIDC sign-in ([#31](https://github.com/eliottraguin/Area/issues/31)) | 12-07 | not started |
| Secret proof ([#33](https://github.com/eliottraguin/Area/issues/33)) | 12-09 | open |
| Real end-to-end run ([#42](https://github.com/eliottraguin/Area/issues/42)) | 12-09 | Issue closed; its acceptance boxes and repeatable run evidence still need checking |
| Android sign-in and monitoring ([#43](https://github.com/eliottraguin/Area/issues/43)) | 12-14 | open |

| What changed | Why | Cost |
| --- | --- | --- |
| The idempotency key is not sent to GitHub or Slack. AREA reserves each write in PostgreSQL and stops on an uncertain outcome. | These two writes are not safe to repeat after a lost response. | A user has to check the provider by hand in that case, and ENG-RETRY still needs a replay. |
| Grants are encrypted from the first connector, not after the MVP. | No token had to be stored in clear while SEC-CRYPTO was pending. | Less left for SEC-CRYPTO: key rotation, tamper demonstration and evidence. |
| Deployment is done with Compose and our own scripts, as planned, on one OVH VPS. | It stays within Docker Compose. | We maintain the rollback ourselves. |
| The workflow editor was in review in the #109 snapshot and has since been integrated ([#40](https://github.com/eliottraguin/Area/issues/40)). | The web flow followed the API implementation. | Recheck the browser acceptance evidence and the deployed build before a demonstration. |
| Android did not go beyond the version and catalogue screens. | Its work was scheduled after the web and server flow. | Sign-in, server address, workflow list and history all remain for the final milestone. |
| Five features worth 11 points added to the selection: SEC-DEPS, SYS-OBS, AI-NODE, AI-REVIEW and AI-MULTIMODAL. ENG-RETRY moves to Alexis-Clemot; SEC-CRYPTO, SEC-GDPR and ENG-ADMIN get owners. | SEC-DEPS was already running in CI, and the other four extend what the MVP built. See [the revision](#revision-of-the-selection-at-the-mvp-milestone). | 30 points left to complete instead of 19, and new dependencies between features. |

Open MVP follow-up includes OIDC sign-in ([#31](https://github.com/eliottraguin/Area/issues/31)), secret-handling evidence ([#33](https://github.com/eliottraguin/Area/issues/33)) and Android sign-in and workflow monitoring ([#43](https://github.com/eliottraguin/Area/issues/43)). The web editor issue [#40](https://github.com/eliottraguin/Area/issues/40) and end-to-end issue [#42](https://github.com/eliottraguin/Area/issues/42) are closed, but their acceptance checkboxes remain unchecked; confirm reproducible evidence before treating their full acceptance as demonstrated. Workflow deletion is tracked in [#123](https://github.com/eliottraguin/Area/issues/123). The service expansion is detailed below.

## Service delivery plan

The final plan selects six services and **13 capabilities**: one trigger and one reaction per service, plus a GitHub issue comment reaction. These are targets from the issues, not a count of capabilities already usable. The minimum common base is five services, at least half using OAuth2, and ten Actions and REActions; [#56](https://github.com/eliottraguin/Area/issues/56) verifies the larger selection on both clients and OAuth2 for at least three services. Test accounts, authorizations, discovery, reconnects and denied access need verification for each provider.

| Service | Trigger target | Reaction target | Delivery and follow-up |
| --- | --- | --- | --- |
| Gmail | Incoming message (`message.received`) | Reply in the original thread | [Gmail reactions](../guides/workflow-execution.md#gmail-reactions) cover replies and standalone sends. Duplicate events, revoked access and uncertain delivery are tested with simulated providers for [#117](https://github.com/eliottraguin/Area/issues/117). |
| GitHub | Issue opened | Create an issue; comment on an issue | Issue creation is used by the MVP. Detecting new issues and making comments executable are tracked in [#118](https://github.com/eliottraguin/Area/issues/118). |
| Slack | New channel message | Post a message | Posting is used by the MVP. The trigger, deduplication and prevention of notification loops are open in [#119](https://github.com/eliottraguin/Area/issues/119). |
| Trello | Card moved between lists | Create a card linked to the source | Both operations and their authorization and test setup are planned in [#49](https://github.com/eliottraguin/Area/issues/49). |
| Google Drive | New file in a selected folder | Create a folder | Both operations, access handling and restart-safe detection are planned in [#50](https://github.com/eliottraguin/Area/issues/50). |
| Google Calendar | Event approaching | Create an event | Both operations, time zones, rescheduling and deduplication are planned in [#51](https://github.com/eliottraguin/Area/issues/51). |

The [MVP guide](../guides/mvp.md) describes the current Gmail → GitHub → Slack workflow. The final demonstration in [#57](https://github.com/eliottraguin/Area/issues/57) extends it to create a GitHub issue, a Trello card and a Drive folder, then post their links to Slack. Calendar is part of the six-service catalogue, not that four-reaction path. The six connector expansion issues are assigned to eliottraguin; [#56](https://github.com/eliottraguin/Area/issues/56) tracks cross-client verification and [#57](https://github.com/eliottraguin/Area/issues/57) tracks the final workflow.

## Integration and delivery

The monorepo contains `server/`, `web/`, `mobile/`, shared packages, `deploy/` and `docs/`. A contract change can ship alongside both clients. The GitHub Actions pipeline runs lint, tests, contract checks, builds and secret scanning on each contribution. On `main`, publish `area-server` and `area-web` to GHCR by commit SHA. The VPS pulls the images, applies migrations and checks version and health. The deployment script restores the previous images if the checks fail ([deployment guide](../guides/deployment.md)). Each release links the images and changelog and includes the Expo/Gradle APK. [Backend and API contract](backend-choice.md) · [Frontend and APK](frontend-choice.md) · [Deployment alternatives](#78-edge-and-deployment-on-the-vps)

## Implementation schedule

The final product requires at least **five services**, with at least half requiring OAuth2 authorisation, and **ten Actions and REActions in total**. The workflow engine must support a meaningful workflow with at least four reaction nodes.

Dates are the start and target dates of each issue on the [project board](https://github.com/users/eliottraguin/projects/3) on 2026-12-14. The board is the reference: when a date moves there, this table follows.

| Start → target | Outcome | Owner | Depends on |
| --- | --- | --- | --- |
| 12-07 → 12-09, overdue | SYS-SECRETS: grep every service log over a full run ([#33](https://github.com/eliottraguin/Area/issues/33)) | TomGatin | A full workflow run |
| 12-15 | SEC-DEPS: blocking demonstrations and security evidence note ([#112](https://github.com/eliottraguin/Area/issues/112)) | TomGatin | Dependency scan history and reproducible threshold tests |
| 12-15 → 12-16 | ENG-ASYNC: worker outage test, capacity by configuration ([#46](https://github.com/eliottraguin/Area/issues/46)) | Dimitri-Collineau | River worker |
| 12-16 → 12-20 | SYS-OBS: immutable records with node inputs, metrics, dashboard and web views ([#113](https://github.com/eliottraguin/Area/issues/113)) | TomGatin | Replay design shared with ENG-RETRY |
| 12-17 → 12-20 | ENG-TEMPLATES ([#54](https://github.com/eliottraguin/Area/issues/54)) | Dimitri-Collineau | Key-path validation, connections |
| 12-18 → 12-20 | ENG-RETRY: configurable policy, dead letter view, replay as a new run ([#47](https://github.com/eliottraguin/Area/issues/47)) | Alexis-Clemot | SYS-OBS immutability |
| 12-19 → 12-20 | SEC-CRYPTO: key rotation and tamper evidence ([#48](https://github.com/eliottraguin/Area/issues/48)) | eliottraguin | Grants already encrypted |
| 01-04 → 01-05 | SYS-BACKUP ([#52](https://github.com/eliottraguin/Area/issues/52)) | TomGatin | SEC-CRYPTO, so dumps only hold ciphertext |
| 01-04 → 01-06 | ENG-ADMIN, linking to SYS-OBS run pages ([#53](https://github.com/eliottraguin/Area/issues/53)) | Alexis-Clemot | SYS-OBS |
| 01-04 → 01-07 | AI-NODE: provider interface, deterministic implementation, cache, dry run and limits ([#114](https://github.com/eliottraguin/Area/issues/114)) | Dimitri-Collineau | A real provider and its key |
| 01-07 → 01-10 | SEC-GDPR: export, deletion and retention, including SYS-OBS records and backups ([#55](https://github.com/eliottraguin/Area/issues/55)) | Alexis-Clemot | SYS-OBS, SYS-BACKUP |
| 01-08 → 01-10 | AI-REVIEW ([#115](https://github.com/eliottraguin/Area/issues/115)) | Dimitri-Collineau | ENG-RETRY resume; Android workflow screens ([#120](https://github.com/eliottraguin/Area/issues/120), [#121](https://github.com/eliottraguin/Area/issues/121)) |
| 01-10 → 01-11 | AI-MULTIMODAL ([#116](https://github.com/eliottraguin/Area/issues/116)) | eliottraguin | Gmail attachments; deterministic processing must also work without AI-NODE |
| 12-15 → 01-10 | Common base: web OIDC and workflow deletion ([#122](https://github.com/eliottraguin/Area/issues/122), [#123](https://github.com/eliottraguin/Area/issues/123)), new Gmail, GitHub and Slack components ([#117](https://github.com/eliottraguin/Area/issues/117)–[#119](https://github.com/eliottraguin/Area/issues/119)), Trello, Google Drive and Google Calendar ([#49](https://github.com/eliottraguin/Area/issues/49)–[#51](https://github.com/eliottraguin/Area/issues/51)), Android registration and services ([#120](https://github.com/eliottraguin/Area/issues/120), [#121](https://github.com/eliottraguin/Area/issues/121)) | Team | Test accounts for each provider |
| 01-11 → 01-16 | Verification: six services on both clients, the four-reaction workflow, accessibility audit, release candidate checks, handover, post-mortem and presentation ([#56](https://github.com/eliottraguin/Area/issues/56)–[#62](https://github.com/eliottraguin/Area/issues/62)) | Team | Every feature above |
| 01-17 | Final release, all 16 selected features verified ([#63](https://github.com/eliottraguin/Area/issues/63)) | TomGatin | Everything above |

## Project tracking and architecture records

The team works in Kanban on a GitHub project board, one issue per task ([project management](../project-management.md)). Architecture decisions are recorded in [`docs/adr/`](../adr/).

## Appendix: Detailed acceptance criteria and deployment decisions

This appendix is the design as written at the Plan milestone, plus [section 6.3](#63-added-at-the-mvp-milestone) for the features added at the MVP milestone. The added-feature designs are proposals to be reviewed by their owners; the linked issues define the acceptance criteria. Where the product differs, [the changes above](#changes-since-the-plan-milestone) prevail.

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
| SEC-DEPS | Final | A "stated severity threshold **blocks** contributions", shown in the automation history or provoked live. Accepted findings "record rationale and compensating measures". |
| SYS-OBS | Final | "Finished runs are **never rewritten**." Metrics use a format "a monitoring tool of the market reads without adaptation". "The history, the metrics and the web views read **one single store** of execution records." |
| AI-NODE | Final | Model access sits behind an abstraction with a real and a **deterministic** implementation, switched by configuration. "Repeated identical work is served without a second outbound call." A key path to an undeclared key is refused when the workflow is saved. |
| AI-REVIEW | Final | "A suspended run **survives a restart** of the application server." A rejected review is "distinguishable from failed". An unanswered review reaches the configured terminal state after a delay the evaluator sets to one minute. |
| AI-MULTIMODAL | Final | The extracted text is "published through the ordinary key path mechanism". "The documented representation of payloads that are not text **matches the data model**." An unsupported format ends the run "without bringing the chain down". |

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
| **ENG-RETRY** (2) | River retries a failed job a bounded number of times with growing delays: `MaxAttempts` and a `NextRetry` policy built from configuration (`RETRY_MAX_ATTEMPTS`, `RETRY_BASE_DELAY`), stated in the documentation before running the failure test. A retry resumes after the last checkpointed node, so finished nodes are never executed again. Each side-effecting REAction carries an idempotency key `run_id:node_id`, sent to the provider when its API accepts one and recorded with the checkpoint otherwise; the remaining window (crash between the third-party call and the checkpoint) is documented per connector. After the last attempt the job is `discarded` (River's dead letter state) and the run is marked failed with its last error; a view lists these runs. A finished run is never modified (SYS-OBS), so "replay" creates a **new run** for the same event and definition, with `replay_of` pointing to the failed run and `origin_run_id` to the first run of the chain. The new run starts with copies of the failed run's succeeded checkpoints, so it resumes after them, and the worker picks it up as any `queued` run. Write reservations and idempotency keys use `origin_run_id` instead of the run's own ID, so a replay never repeats a write that an earlier run of the chain reserved; an uncertain outcome stays stopped until an operator checks the provider. `UNIQUE (event_id)` becomes unique among original runs only (`WHERE replay_of IS NULL`), and a unique `replay_of` allows one replay per failed run. River lives in PostgreSQL, so retries need no broker and also work with both roles in one process (`area all`), as the criterion requires. The planned workflow-engine ADR records how retry, persistence and idempotence depend on each other. | A retry policy and a dead letter queue per consumer in the broker, and idempotency keys that must survive every hop between services. |
| **SEC-CRYPTO** (2) | Only the connections module reads or writes tokens. It encrypts them with AES-256-GCM (Go standard library), a random nonce per encryption, and the connection and user IDs as associated data, so a ciphertext copied onto another row is refused. Each value is stored as `key_id ‖ nonce ‖ ciphertext`. The key comes from the environment (SYS-SECRETS), never from the repository or the database; `api` and `worker` receive it, the `backup` container does not, so dumps only hold ciphertext (which also answers SYS-BACKUP's token criterion). Rotation: `TOKEN_KEYS` holds several keys and `TOKEN_KEY_ACTIVE` names the one used for new writes; a River job re-encrypts the old rows, and the old key is removed once none use it. A failed authentication tag marks the connection as broken and asks the user to reconnect, with no fallback. Tokens use the secret type of SYS-SECRETS, so they never reach the logs. | Better isolation (only the connections service holds the key), but every service that needs a token calls it over the network. |
| **SYS-BACKUP** (2) | A `backup` container runs `pg_dump -Fc` on a schedule, encrypts the dump with `age`, and writes it to a host directory outside the database container. Each dump is checked (`pg_restore -f /dev/null`) to catch truncated archives. One script restores it. The dump also contains the queue: pending jobs come back on restore, which is safe because nodes are idempotent. The worst-case data loss equals the schedule interval. | N dumps not consistent with each other, plus the broker state; restoring one service can resurrect references that other services have deleted. |
| **SEC-GDPR** (2) | Export: the privacy module reads every table through the other modules' ports and writes one JSON file. Deletion: one transaction with `ON DELETE CASCADE` (POC: 0 partial users), plus a River job **inserted in the same transaction** that revokes third-party tokens (RFC 7009 where the provider supports it; local destruction otherwise, documented per provider) and retries if the provider is down. Retention: a River periodic job deletes runs older than N days. Backups: deleted data disappears when the backup rotates (stated delay = backup retention). | A saga across 5 or more services; the POC shows partial deletion without an outbox, and the outbox has to be written for every service. |
| **ENG-ADMIN** (2) | An admin module in the same API with a role middleware. Sessions are opaque and stored in the database, so disabling a user deletes their sessions and takes effect immediately (a long-lived stateless JWT would stay valid). Disabling a service sets a flag that the hooks and the engine read from the same database, so it also takes effect immediately. Admin DTOs never include tokens, and only the connections module can decrypt them. The audit row is inserted in the same transaction as the change, so no change can exist without its audit. | The "disabled" state must be propagated to every service (events plus local caches), and audit consistency must be maintained across services. |
| **ENG-TEMPLATES** (3) | Export: a versioned JSON file (`schema_version`) signed with HMAC-SHA256 (server key), with no credentials. Import: the workflows module validates the structure against a JSON Schema, then asks the catalog port (do the node types and keys exist?) and the connections port (is each service subscribed? if not, its name is reported). Everything happens in one transaction, so nothing is created on any error. | A distributed transaction across workflows, connections and catalog, with compensation to guarantee "nothing is created". |

### 6.3 Added at the MVP milestone

| Feature | A2 design (retained) | A4 additional cost |
| --- | --- | --- |
| **SEC-DEPS** (1) | Already running, as described in [dependency scanning](../security/dependency-scanning.md): `govulncheck` on `server/` blocks any vulnerability reachable from our code, `pnpm audit` blocks high and critical findings across `web/`, `mobile/` and `packages/`, and Trivy blocks fixable high and critical findings in `area-server` and `area-web` before they are published. The same jobs run every day on `main` and open an issue labelled `security` when they fail; Dependabot alerts complete them. Accepted findings go in both the documented table and the tool's ignore list, with an expiry date. The Go and JavaScript jobs passed in [CI run 49278337326](https://github.com/eliottraguin/Area/actions/runs/49278337326). Demonstrating the blocking thresholds and completing the security evidence note remain in [#112](https://github.com/eliottraguin/Area/issues/112). | One scan per service and per image, with the same tools. |
| **SYS-OBS** (3) | **One store**: the `runs` and `run_checkpoints` tables the engine already writes. Each run keeps a snapshot of the workflow name and owner, so the record still names its AREA and user; each checkpoint stores the node's resolved inputs next to its output, through the same redaction as the logs (SYS-SECRETS), so no token reaches a record. **Immutability** is enforced by PostgreSQL, not only by the code: a trigger refuses any `UPDATE` of a run in a final status and of its checkpoints. A replay creates a new run instead of reopening the failed one (see ENG-RETRY in 6.2). **Deletion** removes a run whole, with its checkpoints through the existing `ON DELETE CASCADE` from `runs`, and only in two cases: the retention job (SEC-GDPR) and account deletion. Today `runs` also cascade from `workflows` and from `hook_events`, so deleting a workflow erases its history. The relationships change as follows: `runs` gets its own `user_id` with `ON DELETE CASCADE` to `users`, so account deletion still removes every run; the `workflow_id` and `event_id` foreign keys become nullable with `ON DELETE SET NULL`, so deleting a workflow or its events leaves the runs in place; the trigger node's checkpoint keeps the redacted event it read, so a record does not need `hook_events`. The immutability trigger allows exactly one change on a finished run: setting `workflow_id` or `event_id` to `NULL` when the referenced row is deleted. **Metrics**: `GET /metrics` on `api`, in the Prometheus text format, reachable on the internal network only. A collector computes run count, failures and a duration histogram from the same tables at scrape time, so metrics survive restarts and never disagree with the history. A `prometheus` container scrapes it, and a `grafana` container starts with its data source and dashboard provisioned from files in `deploy/`, its admin password coming from the environment. **Web**: a statistics page for a chosen period (run count, failure rate, AREA with the most failures) and a page per run, both reading the same tables; ENG-ADMIN links to these pages. | Each service exports its own metrics, and following one run across services requires distributed tracing. |
| **AI-NODE** (3) | An `ai` module exposes one interface for model access. Each provider is a service of the catalogue, so a node chooses its provider among those the administrator lists in `AREA_AI_PROVIDERS` (`openai`, `claude`, `gemini`, `ollama`). Claude is called with its official SDK; OpenAI, Gemini and Ollama share one adapter for the chat completions API. Each user connects their own API key, stored encrypted as the other grants; Ollama is the instance's own server and needs none. The administrator chooses the models and the Ollama address: users never give one. `AREA_AI_OFFLINE` replaces every provider with a deterministic one that derives its answer from the input alone, so a run is reproducible with nothing leaving the machine. Two use cases with declared shapes: summarize a bug report (input: text; output: `summary`) and draft a reply (input: the summary; output: `draft`). Output keys are declared per node instance and checked by the existing key-path validation when the workflow is saved. A cache table keyed by a hash of the provider, model, instructions and input serves repeated work without a call, for the same user and for 30 days. A dry-run endpoint returns the exact request a node would send, without sending it. Maximum input size, call timeout and a daily quota per user are configuration; reaching one fails the node with an error that names the limit, shown in the run history. | A separate AI service adds a network hop and its own quota store; the abstraction stays the same. |
| **AI-REVIEW** (2) | A `review` node makes no model call. When the engine reaches it, it writes a `reviews` row (run, node, proposed value, deadline) and sets the run to a new `waiting_review` status in the same transaction, then ends the River job: no later node runs, and the state, held in PostgreSQL, survives a restart of `api` or `worker`. Approval, on the web only, stores the approved or edited value as the node's checkpoint output and enqueues a job that resumes the run after its last checkpoint, as an ENG-RETRY replay does, so later nodes read the edited value through the ordinary key path. Rejection ends the run as `rejected`, a status distinct from `failed`. A River job scheduled at the deadline applies the node's configured terminal state if the review is still pending; the delay is node configuration and accepts one minute. Android lists pending reviews without acting on them. SYS-OBS treats a waiting run as unfinished. | The suspended state and the resume message cross service boundaries, and one service must own the deadline scheduler. |
| **AI-MULTIMODAL** (2) | The Gmail trigger publishes attachment references, not bytes: identifier, media type, size and name. Binary content never enters the JSON stored with runs and checkpoints. An `extract_text` node fetches the image from Gmail when it runs, keeps it in memory only and publishes `text` through the ordinary key path; only that text is stored, in the checkpoint, under the run retention. It uses the AI-NODE interface: the real provider reads the image, and the shared deterministic implementation returns text derived from the image bytes, identical for identical input. Maximum size (checked on the metadata, before download) and processing time are configuration. A media type outside the allow list is refused at the node with a reason naming it; the run ends `failed` like any node error, and other runs are unaffected. | Binary payloads travel between services or through shared storage, which then needs its own retention. |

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

### Catalogue features not selected

At the Plan milestone this table listed cheap extensions as possible replacements. At the MVP milestone, SEC-DEPS, SYS-OBS, AI-NODE and AI-REVIEW from it were selected, with AI-MULTIMODAL ([section 6.3](#63-added-at-the-mvp-milestone)). The selection is now frozen; the features below stay outside it.

| Feature | Cat. | Why it is cheap here | Remaining work |
| --- | --- | --- | --- |
| **SEC-AUTH** | 2 | The common base already has a single-use server-side `state`, PKCE on both clients and an exact redirect allow list (see the [backend design](backend-choice.md)). | Rate limits on registration and login (`go-chi/httprate`, client IP from the header Caddy sets, `429` with `Retry-After`, no permanent lockout), limited attempts logged with address and time but never the password, two documented attack indicators, the same demonstrations on mobile (development build), and a security evidence note. |
| **ENG-EXT** | 2 | The connector registry and ports in the [backend design](backend-choice.md#73-internal-structure-modules-and-ports) already describe a common interface; `about.json` is generated from the registry. HOWTOCONTRIBUTE is mandatory anyway. | Make sure the last connector's commit touches only its package and its registration; Verify the extension process by adding a minimal node. |
| SEC-SSRF | 2 | Hooks and REActions can share an outbound HTTP policy. | Apply destination checks to connector traffic, including DNS resolution and redirects. |
| SYS-K8S | 3 | The API and worker already deploy from the same image in separate roles. | Add Kubernetes manifests and shared rate-limit state if running multiple API replicas with rate limiting. |
