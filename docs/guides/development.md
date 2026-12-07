# Development guide

How to set up a machine, run each part of AREA locally, and run the same
checks as CI before pushing.

- [1. Prerequisites](#1-prerequisites)
- [2. First-time setup](#2-first-time-setup)
- [3. Configuration](#3-configuration)
- [4. Run the server](#4-run-the-server)
- [5. Run the web client](#5-run-the-web-client)
- [6. Run the mobile client](#6-run-the-mobile-client)
- [7. Run everything together](#7-run-everything-together)
- [8. Checks: lint, type check, tests, build](#8-checks-lint-type-check-tests-build)
- [9. Code generation](#9-code-generation)
- [10. Troubleshooting](#10-troubleshooting)

## 1. Prerequisites

| Tool | Version | Used for |
| --- | --- | --- |
| Go | the `go` line of [`server/go.mod`](../../server/go.mod) or newer | server. The `toolchain` line of `go.mod` is downloaded automatically if your Go is older. |
| Node.js | 26 ([`.nvmrc`](../../.nvmrc)) | web and mobile clients, tooling |
| pnpm | the `packageManager` field of [`package.json`](../../package.json) | JavaScript workspace |
| Docker | Engine 24+ with BuildKit | images, APK build |
| golangci-lint | v2.15.0 (same as CI) | server lint, optional locally |
| Android SDK + JDK 17 | optional | only for `expo run:android`; the APK itself builds in Docker |

### Ubuntu 26.04

```sh
sudo apt install golang-go git curl
git clone git@github.com:eliottraguin/Area.git && cd Area
# Node.js 26 through nvm (install nvm first: https://github.com/nvm-sh/nvm#installing-and-updating)
nvm install && nvm use          # reads .nvmrc
# pnpm, at the version pinned in package.json
npm install --global "$(node -p "require('./package.json').packageManager")"
# golangci-lint, at the version CI uses
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
```

Then continue with [first-time setup](#2-first-time-setup) (skip the clone).

Docker: follow [Install Docker Engine on Ubuntu](https://docs.docker.com/engine/install/ubuntu/),
then add yourself to the `docker` group.

### Nix

`nix develop` provides Go, gopls, golangci-lint, Node.js, pnpm, gitleaks,
lefthook, SQLite and PostgreSQL clients. Docker still comes from the host.

## 2. First-time setup

```sh
git clone git@github.com:eliottraguin/Area.git && cd Area   # if not done yet
pnpm install            # JavaScript dependencies of the whole workspace
                        # + git hooks (lefthook), see CONTRIBUTING.md
cd server && go mod download && cd ..
```

`pnpm install` refuses to run dependency install scripts that are not
explicitly allowed in [`pnpm-workspace.yaml`](../../pnpm-workspace.yaml)
(`allowBuilds`). If a new dependency needs one, allow it there on purpose.

## 3. Configuration

Every variable the product reads is listed with a harmless default in
[`.env.example`](../../.env.example). Programs read the **environment only**;
nothing loads a `.env` file automatically. To use one:

```sh
cp .env.example .env            # .env is git-ignored
set -a && . ./.env && set +a    # export it into the current shell
```

| Variable | Read by | Default | Meaning |
| --- | --- | --- | --- |
| `AREA_HTTP_ADDR` | server | `:8080` | address the API listens on |
| `SITE_ADDRESS` | web image (Caddy) | `:80` | site address; a domain name enables automatic HTTPS |
| `API_UPSTREAM` | web image (Caddy) | `api:8080` | where `/api` is forwarded |
| `AREA_API_URL` | web dev server | `http://localhost:8080` | where the Vite dev server forwards `/api` |
| `AREA_DATABASE_URL` | server (`api`, `worker`) | none | PostgreSQL connection string of the runtime role |
| `AREA_DATABASE_MIGRATE_URL` | server (`migrate`) | none | PostgreSQL connection string of the migrate role, which owns the schema |
| `AREA_DATABASE_RUNTIME_ROLE` | server (`migrate`) | `area_app` | role that `migrate` grants data access to |
| `AREA_TEST_DATABASE_URL` | server tests | none | PostgreSQL superuser URL for the persistence tests; they are skipped without it |
| `EXPO_PUBLIC_API_URL` | mobile (at bundle time) | `http://10.0.2.2:8080` | server address used by the app (10.0.2.2 is the host seen from the Android emulator) |

Never put a real secret in `.env.example`. A pull request that reads a new
variable adds it to `.env.example` and to this table.

## 4. Run the server

```sh
cd server
go run ./cmd/area api                 # listens on :8080
AREA_HTTP_ADDR=:9090 go run ./cmd/area api   # another port
```

The `area` binary has one command per role:

| Command | Purpose |
| --- | --- |
| `area api` | serve the HTTP API |
| `area migrate up` | apply the database schema as the migrate role (see [database](database.md)) |
| `area healthcheck` | call `/health` of a running API on `AREA_HTTP_ADDR`; exit 0 when healthy (used by the container health check) |
| `area version` | print the version and commit |

Endpoints implemented today:

```sh
curl localhost:8080/health          # {"checks":[],"status":"ok"}  (503 when a check fails)
curl localhost:8080/version         # {"commit":"…","version":"dev"}
curl localhost:8080/about.json      # caller address, server time, services (none yet)
curl localhost:8080/services        # {"services":[]}
curl localhost:8080/openapi.json    # the API description served by the server
```

The other operations are described but not implemented: the public ones answer
`501`, those that need a session answer `401`.

### API reference

Open <http://localhost:8080/docs> to browse every operation with its
parameters, statuses and examples (behind Caddy: `/api/docs`). The page loads
its viewer from `cdn.jsdelivr.net`, so the browser needs Internet access.

To send requests from the page to a server started with `go run`, select the
server `http://localhost:8080` there: the default one, `/api`, is for Caddy.

`go run` does not embed the git commit, so `/version` reports `unknown`.
Build a binary to get it:

```sh
go build -o bin/area ./cmd/area && ./bin/area version    # dev <commit>
```

Stop the server with `Ctrl+C`: it finishes in-flight requests before exiting.

## 5. Run the web client

```sh
pnpm --filter @area/web dev         # http://localhost:5173
```

The dev server forwards `/api/*` to the server with the `/api` prefix
removed, exactly like Caddy in production, so start the server first (or set
`AREA_API_URL`). The page shows the server version and the list of services,
in English or French. The language follows the browser until the user picks one,
which the browser then remembers.

The built client calls the API at `/api`. `VITE_API_URL` changes that address
at build time; another origin only works if it allows cross-origin requests,
which the server does not yet.

Production build and local preview:

```sh
pnpm --filter @area/web build       # static files in web/dist
pnpm --filter @area/web preview
```

## 6. Run the mobile client

```sh
pnpm --filter @area/mobile start    # Metro bundler + QR code
```

| Target | How | Server address to use |
| --- | --- | --- |
| Phone with **Expo Go** (SDK 58) | scan the QR code | `EXPO_PUBLIC_API_URL=http://<your LAN IP>:8080 pnpm --filter @area/mobile start` |
| Android emulator with Expo Go | press `a` in the Metro terminal | default (`http://10.0.2.2:8080`) |
| Development build (native code, needed for OAuth later) | `pnpm --filter @area/mobile android` (`expo run:android`, requires the Android SDK and JDK 17) | default on the emulator |

The phone and the computer must be on the same network, and the server must
listen on all interfaces (the default `:8080` does).

The app shows the server version and the list of services, in English or
French. The language follows the device until the user picks one, which the
app then remembers.

Expo Go is enough for the current screens. Login with OAuth/OIDC will need a
development build, because Expo Go cannot use our custom redirect scheme.

Building and installing the release APK is described in the
[Android guide](android.md).

## 7. Run everything together

Three terminals:

```sh
cd server && go run ./cmd/area api        # 1. API on :8080
pnpm --filter @area/web dev               # 2. web on :5173
pnpm --filter @area/mobile start          # 3. mobile
```

To run the production images instead (Caddy in front of the API), see
[Building and running the images](building.md#run-the-images-together).
A Docker Compose stack will replace these steps once the database and the
worker exist.

## 8. Checks: lint, type check, tests, build

Run them before pushing: CI runs the same commands and blocks the merge when
one fails.

### Whole repository

```sh
pnpm lint          # OpenAPI lint (Spectral) + web (oxlint) + mobile (ESLint)
pnpm typecheck     # api-client, i18n, web, mobile
pnpm test          # web (Vitest) + mobile (Jest)
pnpm build         # web (Vite) + mobile (expo export)
```

### Server

```sh
cd server
golangci-lint run              # lint, formatting, module boundaries (depguard)
go test -count=1 -race ./...   # unit tests, contract and fixture tests
go build ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...   # dependency vulnerabilities
```

### One component

```sh
pnpm --filter @area/web <lint|typecheck|test|build>
pnpm --filter @area/mobile <lint|typecheck|test|build>
cd server && go test -count=1 -run 'Contract|Fixture' ./internal/api    # only the contract and fixtures
```

### Dependency audit (JavaScript)

```sh
pnpm audit                       # every advisory
pnpm audit --audit-level high    # what blocks CI
```

## 9. Code generation

The API description [`api/openapi.yaml`](../../api/openapi.yaml) is the source
of truth. Two files are generated from it and committed:

| Generated file | Command |
| --- | --- |
| `server/internal/api/api.gen.go` | `cd server && go generate ./...` |
| `packages/api-client/src/schema.gen.ts` | `pnpm generate` |

Never edit them by hand. CI regenerates both and fails if the result differs
from what is committed. The full procedure for an API change is in
[CONTRIBUTING.md](../../CONTRIBUTING.md#changing-the-api).

### Fixtures

[`api/fixtures/`](../../api/fixtures/) holds example responses that the web and
Android clients can develop against before the server implements an operation.
Each file is named `<operationId>/<status>[-<label>].json`, for example
`getRun/200-failed.json`.

`go test` checks that every fixture matches the response that the contract
declares for that operation and status, and that the server already gives
`getHealth/200.json` and `getAccount/401.json`. Renaming a field or changing
a status makes it fail.

Keep `-count=1`: the fixtures are outside the Go module, so without it Go can
report a cached success after a fixture changed.

To run a client against the fixtures instead of the server, start them and
change the API address of the client:

```sh
pnpm fixtures                                             # terminal 1, port 4010
AREA_API_URL=http://localhost:4010 pnpm --filter @area/web dev            # web
EXPO_PUBLIC_API_URL=http://10.0.2.2:4010 pnpm --filter @area/mobile start # Android emulator
```

`FIXTURES_DELAY_MS=3000` delays every answer and `FIXTURES_FAIL=1` makes every
request fail with a `503`, to see the loading and error states. On a phone,
also set `HOST=0.0.0.0` and use the computer's address on the local network.

## 10. Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `go: downloading go1.26.x` on the first build | expected: `go.mod` pins a patched toolchain and Go fetches it once |
| `ERR_PNPM_IGNORED_BUILDS` during `pnpm install` | a new dependency wants to run an install script; decide, then list it under `allowBuilds` in `pnpm-workspace.yaml` |
| `ERR_PNPM_OUTDATED_LOCKFILE` in CI | a `package.json` changed without the lockfile; run `pnpm install` and commit `pnpm-lock.yaml` |
| The web page says "The server cannot be reached." | the server is not running on `AREA_API_URL` (default `localhost:8080`) |
| The app on a phone cannot reach the server | `EXPO_PUBLIC_API_URL` still points to `10.0.2.2`; use the computer's LAN IP, then restart Metro with `--clear` |
| `bind: address already in use` | another process uses the port; choose another with `AREA_HTTP_ADDR` |
| Git hooks do not run | run `pnpm install` (it installs them) or `pnpm exec lefthook install` |
