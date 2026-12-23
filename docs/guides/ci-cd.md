# CI/CD guide

What runs on GitHub Actions, when, what each job checks, how to publish a
release, and what to do when a job fails.

- [Workflows at a glance](#workflows-at-a-glance)
- [CI: every pull request and every push to main](#ci-every-pull-request-and-every-push-to-main)
- [Images](#images)
- [Releases](#releases)
- [Daily security scan and Dependabot](#daily-security-scan-and-dependabot)
- [Repository settings](#repository-settings)
- [When a job fails](#when-a-job-fails)
- [Maintaining the workflows](#maintaining-the-workflows)

## Workflows at a glance

| Workflow | Trigger | Purpose |
| --- | --- | --- |
| [`ci.yml`](../../.github/workflows/ci.yml) | pull request, push to `main`, manual | checks every contribution; on `main`, publishes the images |
| [`release.yml`](../../.github/workflows/release.yml) | tag `vX.Y.Z` | GitHub release with images, changelog and APK |
| [`security.yml`](../../.github/workflows/security.yml) | daily at 05:17 UTC, manual | re-scans dependencies and published images, opens an issue on failure |
| [`dependency-scan.yml`](../../.github/workflows/dependency-scan.yml) | called by CI and security | `govulncheck` and `pnpm audit` |
| [`android.yml`](../../.github/workflows/android.yml) | called by CI and release | builds the APK in its container |
| [`mirror.yml`](../../.github/workflows/mirror.yml) | push to `main` | mirrors the repository to the Epitech organisation |

Jobs that publish (images, releases, issues) only run in
`eliottraguin/Area`, never in the Epitech mirror.

## CI: every pull request and every push to main

| Job | Checks | Same command locally |
| --- | --- | --- |
| Contract | Spectral lint of `api/openapi.yaml`; generated Go and TypeScript code is up to date | `pnpm lint:api`, then `go generate ./...` in `server/` and `pnpm generate`, and `git status` shows nothing |
| Contract breaking changes (pull requests) | `oasdiff` compares the contract with the base branch; the run summary lists every change | `go run github.com/oasdiff/oasdiff@v1.41.0 breaking <old.yaml> api/openapi.yaml` |
| Server | golangci-lint (with module boundaries), `go test -race` with coverage (including the contract and the client fixtures), build | `golangci-lint run && go test -count=1 -race ./... && go build ./...` in `server/` |
| Web client | lint, type check, tests, build | `pnpm --filter @area/web <lint\|typecheck\|test\|build>` |
| Mobile client | lint, type check, tests, `expo export` | `pnpm --filter @area/mobile <lint\|typecheck\|test\|build>` |
| Secret scan | gitleaks over every commit the change would merge (the whole history of `main` plus the branch) | `gitleaks git --log-opts="--full-history HEAD" --redact .` |
| Dependencies | `govulncheck` (any reachable vulnerability), `pnpm audit` (high and critical) | see the [development guide](development.md#8-checks-lint-type-check-tests-build) |
| Android APK | builds the APK (debug key), only when `mobile/`, `packages/api-client/`, `packages/i18n/`, `package.json`, `pnpm-lock.yaml`, `pnpm-workspace.yaml` or the Android workflow changed, or on **Run workflow**. The generated `schema.gen.ts` and the mobile tests do not count: they cannot change the APK | see the [Android guide](android.md#build-the-apk-locally) |
| Android APK (main), `main` only | same trigger, signed with the release key; fails if a signing secret is missing | — |
| Android APK (dev build), **Run workflow** only | development build with `expo-dev-client` | see the [Android guide](android.md#development-build-oidc-redirect-testing) |
| Publish android-latest, `main` only | once the APK, the mobile checks and the scans passed, and only if the commit is still the head of `main`: replaces the pre-release's assets, then moves the `android-latest` tag. A fixed download link for the latest APK | see the [Android guide](android.md#get-an-apk-from-ci-or-a-release) |
| Image (server, web) | builds the image and scans it with Trivy, without any write permission | see [building](building.md#build-the-images) |
| Publish (server, web), `main` only | pushes the exact image that was scanned, tagged with the commit SHA and `main` | — |
| CI result | green only when every job above passed or was skipped on purpose | — |

**CI result** is the one status to require in branch protection: adding or
renaming a job does not change the protection rule.

Each run's summary page shows the server coverage, the contract changes, the
full `pnpm audit` and `govulncheck` reports, and the published image digests.
The APK of a pull request is downloadable from **Artifacts** for 14 days; the
latest `main` APK stays at [`android-latest`](https://github.com/eliottraguin/Area/releases/tag/android-latest).

## Images

On every push to `main` (that is, every merged pull request), after all
checks pass:

1. `area-server` and `area-web` are built once, with the version
   (`git describe`) and the commit embedded.
2. Trivy scans the built image; HIGH or CRITICAL findings with a fix block the
   publication. This job has no write permission.
3. The *Publish* job, which alone can write to the registry, loads that exact
   image and pushes it as `ghcr.io/eliottraguin/<image>:<full commit sha>`,
   then moves the `main` tag to it.

Pull requests run steps 1 and 2 only. See
[building](building.md#use-the-published-images) to pull and run them.

## Releases

Releases follow [Semantic Versioning](https://semver.org/) and are cut from
`main`:

```sh
git switch main && git pull
git cliff --unreleased              # preview the changelog (optional)
git tag -a v1.2.0 -m "v1.2.0"
git push origin v1.2.0
```

`release.yml` then:

1. **Checks**, before writing anything: the tag points at a commit of `main`;
   the four Android signing secrets exist; and the **CI result** of that
   commit is green (it waits up to 30 minutes if CI is still running). CI
   result covers every job, including the image publication and the Android
   build when it ran.
2. Builds the APK with `versionName 1.2.0` and `versionCode 1002000`, signed
   with the release key, and the server address from `AREA_PUBLIC_API_URL`.
3. **Publishes**, in one final job:
   - tags both images of that commit `v1.2.0` (nothing is rebuilt);
   - creates the GitHub release with the changelog since the previous tag
     (git-cliff, [`cliff.toml`](../../cliff.toml)), `docker pull` commands
     with digests, the APK, `SHA256SUMS`, and `SIGNER.txt`.

### When a release fails

- **During the checks** (step 1): nothing was written. Fix the cause (land the
  fix on `main`, set the secrets…), then delete and recreate the tag:
  `git push --delete origin v1.2.0 && git tag -d v1.2.0`, then tag the right
  commit.
- **During the APK build** (step 2): nothing was written. Re-run the failed
  jobs, or delete and recreate the tag as above.
- **During publication** (step 3): image tags may already exist. **Re-run the
  failed job**: re-tagging and creating the release are idempotent, so the
  re-run converges to a complete release.
- **Abandoning a version** after step 3 started: deleting the git tag does
  *not* remove the `v1.2.0` image tags. They still point at the images of the
  commit that was tagged, so they are not wrong. Re-releasing the same version
  on another commit moves them. Do not delete package versions in GHCR to
  remove a tag: that also deletes the image and its commit SHA tag.

## Daily security scan and Dependabot

`security.yml` runs every day, even without any push, so a vulnerability
disclosed after a merge is still caught:

- the dependency scan, with the same thresholds as CI;
- Trivy on the images currently published for `main`;
- on failure, an issue labelled `security` is opened (or commented).

Dependabot ([`.github/dependabot.yml`](../../.github/dependabot.yml)) opens
weekly update pull requests for GitHub Actions, Go modules, the pnpm workspace
and Docker base images, plus immediate security pull requests once enabled
(see below). Thresholds, reports and accepted findings are described in
[dependency scanning](../security/dependency-scanning.md).

## Repository settings

These settings live on GitHub, not in the repository. On a personal
repository only the owner can change them.

| Setting | Where | Why |
| --- | --- | --- |
| Require the **CI result** status on `main` | Settings, then Branches (or Rules), then a rule for `main` | no merge with a failing check |
| Label `api:breaking` | Issues, then Labels, or `gh label create api:breaking --repo eliottraguin/Area` | lets an agreed breaking contract change through |
| Public GHCR packages | profile, then Packages, then `area-server` / `area-web`, then Package settings, then Change visibility | the evaluator pulls images without credentials. Irreversible. |
| Dependabot alerts and security updates | Settings, then Advanced Security | alerts and automatic fix pull requests |
| Android signing secrets | Settings, then Secrets and variables, then Actions | required by releases, see the [Android guide](android.md#release-signing) |
| Variable `AREA_PUBLIC_API_URL` | Settings, then Secrets and variables, then Actions, then Variables | HTTPS server address baked into CI and release APKs |

## When a job fails

| Failing job or message | Meaning | Fix |
| --- | --- | --- |
| Contract: *Generated code does not match api/openapi.yaml* | the contract changed without regenerating, or a generated file was edited | `go generate ./...` in `server/`, `pnpm generate`, commit the result |
| Contract: Spectral error or warning | the description breaks a lint rule (missing description, unused component…) | fix `api/openapi.yaml`; `pnpm lint:api` shows the same output |
| Contract breaking changes | an operation, field or status that clients rely on was removed or changed | make the change additive, or agree on it with the client owners and add the `api:breaking` label |
| Server: `depguard` | an import crosses a module boundary | call the other module's port (its root package) instead of its internals |
| Server: `forbidigo` or `log` not allowed | `fmt.Println` or the `log` package | log with `log/slog` |
| Server: `TestContract` | a response does not match the description, or an operation has no test case | fix the handler or the contract; add a case to `contract_test.go` |
| Server: `TestFixtures…` or `TestServerAnswersLikeTheFixtures` | a file of `api/fixtures/` no longer matches the contract or the server | fix the fixture, the contract or the handler; locally `go test -count=1 -run Fixture ./internal/api` in `server/` |
| Secret scan, real secret | a secret is in a commit | **revoke the secret first**, then remove it from the history; a new commit does not erase it |
| Secret scan, false positive | an example value (documentation, test fixture) looks like a secret | add the exact value to [`.gitleaks.toml`](../../.gitleaks.toml) with a description, in the same pull request; never allowlist a path |
| Dependencies: `govulncheck` | a vulnerability is reachable from our code | upgrade the module (`go get <module>@<fixed version>`) or the Go toolchain (`go get toolchain@go1.X.Y`) |
| Dependencies: `pnpm audit` | a HIGH or CRITICAL advisory | upgrade the package; if impossible, record an accepted finding |
| Image: Trivy | a fixable HIGH or CRITICAL vulnerability in the image | bump the base image in the `Dockerfile`; for a dependency of the Caddy binary, add a `--replace` line in `web/Dockerfile`; otherwise record an accepted finding in `.trivyignore` |
| `ERR_PNPM_OUTDATED_LOCKFILE` | `package.json` changed without the lockfile | `pnpm install`, commit `pnpm-lock.yaml` |
| Android APK: Gradle out of memory or disk | runner limits | rerun; if it persists, see `org.gradle.*` in `mobile/plugins/withReleaseBuild.js` |
| Release: *CI result is 'failure'* | CI failed on the tagged commit | fix `main`, then tag the new commit |
| Release: *A release APK must be signed with the release key* | an `ANDROID_*` secret is missing | create the secrets (repository owner), then re-run |

To rerun a job: open the run, then **Re-run failed jobs**.

## Maintaining the workflows

- Third-party actions are pinned by commit SHA, with the version in a comment.
  Dependabot updates both. Do not replace a SHA with a tag: tags can be moved
  to malicious code.
- Jobs get the minimum permissions (`contents: read` by default); write
  permissions are granted per job.
- Lint workflow changes before pushing:
  `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12`.
- Tool versions used by CI: golangci-lint `v2.15.0`, gitleaks `8.30.1`,
  oasdiff `v1.41.0`, govulncheck `v1.1.4`, Trivy `v0.76.2`. Update them in the workflows and in
  this guide together.
