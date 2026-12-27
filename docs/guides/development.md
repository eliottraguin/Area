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
| `AREA_HTTP_ADDR` | server | `:8080` | address the API listens on (the worker serves only `/health` there) |
| `AREA_API_PORT` | Compose and local configuration | `8080` | API listen port used by the API and Caddy upstream; separate from the public web port |
| `SITE_ADDRESS` | web image (Caddy) | `:80` | site address; a domain name enables automatic HTTPS |
| `API_UPSTREAM` | web image (Caddy) | `api:8080` | where `/api` is forwarded |
| `AREA_API_URL` | web dev server | `http://localhost:8080` | where the Vite dev server forwards `/api` |
| `VITE_API_URL` | web (at build time) | `/api` | API address built into the web client; not the proxy target, which is `AREA_API_URL` |
| `AREA_DATABASE_URL` | server (`api`, `worker`) | none | PostgreSQL connection string of the runtime role |
| `AREA_DATABASE_MIGRATE_URL` | server (`migrate`) | none | PostgreSQL connection string of the migrate role, which owns the schema |
| `AREA_DATABASE_RUNTIME_ROLE` | server (`migrate`) | `area_app` | role that `migrate` grants data access to |
| `AREA_TEST_DATABASE_URL` | server tests | none | PostgreSQL superuser URL for the persistence tests; they are skipped without it |
| `AREA_TRUST_PROXY_HEADERS` | server (`api`) | `false` | accept the client address set by Caddy; enable only when the API listener is isolated from untrusted clients |
| `AREA_TEST_OIDC_BROWSER` | server tests | off | set to `1` for the [Chromium OIDC check](oidc.md#verification) |
| `AREA_OIDC_GOOGLE_CLIENT_ID` | server (`api`) | none | OAuth web client ID for [Google sign-in](oidc.md) |
| `AREA_OIDC_GOOGLE_CLIENT_SECRET` | server (`api`) | none | secret for the sign-in client |
| `AREA_OIDC_GOOGLE_REDIRECT_URL` | server (`api`) | none | exact Google callback, including `/api` behind Caddy |
| `AREA_OIDC_WEB_RETURN_URL` | server (`api`) | none | exact web return page for the single-use code |
| `AREA_OIDC_NATIVE_RETURN_URL` | server (`api`) | none | set to `area://oauth/callback` |
| `AREA_OIDC_STATE_KEY` | server (`api`) | none | separate base64-encoded 32-byte key for temporary provider verifiers |
| `AREA_GOOGLE_CLIENT_ID` | server (`api`, `worker`) | none | Google OAuth client ID; when set, enables starting Gmail consent |
| `AREA_GOOGLE_CLIENT_SECRET` | server (`api`, `worker`) | none | Google OAuth client secret used to exchange authorization codes |
| `AREA_GOOGLE_REDIRECT_URL` | server (`api`, `worker`) | none | callback URL registered with Google |
| `AREA_GITHUB_CLIENT_ID` | server (`api`, `worker`) | none | GitHub OAuth App client ID. Leave empty to disable GitHub consent |
| `AREA_GITHUB_CLIENT_SECRET` | server (`api`, `worker`) | none | GitHub OAuth App secret for code exchange, renewal and revocation |
| `AREA_GITHUB_REDIRECT_URL` | server (`api`, `worker`) | none | callback URL registered with GitHub |
| `AREA_SLACK_CLIENT_ID` | server (`api`, `worker`) | none | Slack app client ID; leave empty to disable Slack consent |
| `AREA_SLACK_CLIENT_SECRET` | server (`api`, `worker`) | none | Slack app client secret for user authorization and token renewal |
| `AREA_SLACK_REDIRECT_URL` | server (`api`, `worker`) | none | callback URL registered with Slack |
| `AREA_OAUTH_RETURN_URL` | server (`api`, `worker`) | none | exact client return URL allowed for web consent |
| `AREA_OAUTH_STATE_KEY` | server (`api`, `worker`) | none | stable base64-encoded 32-byte secret shared by API instances for OAuth PKCE |
| `AREA_OAUTH_TOKEN_KEY` | server (`api`, `worker`) | none | separate stable base64-encoded 32-byte key for encrypting service grants |
| `AREA_CONFIRMATION_KEY` | server (`worker`) | none | stable 32-byte key encoded in base64; shared by all workers so retries produce the same code |
| `AREA_SMTP_ADDR` | server (`worker`) | none | SMTP relay in `host:port` form, required to start the worker |
| `AREA_SMTP_FROM` | server (`worker`) | none | sender address authorized by the relay |
| `AREA_SMTP_USERNAME`, `AREA_SMTP_PASSWORD` | server (`worker`) | none | optional pair for relay authentication over TLS |
| `AREA_SMTP_ALLOW_PLAINTEXT` | server (`worker`) | `false` | allows a local test relay without STARTTLS |
| `EXPO_PUBLIC_API_URL` | mobile (at bundle time) | `http://10.0.2.2:8080` | server address used by the app (10.0.2.2 is the host seen from the Android emulator); `http://10.0.2.2:8000/api` against the Compose stack |
| `POSTGRES_PASSWORD`, `AREA_MIGRATE_PASSWORD`, `AREA_APP_PASSWORD` | Compose | none | passwords of the superuser and the two roles of the Compose stack; Compose builds the database URLs from them |
| `AREA_WEB_PORT` | Compose | `8000` | host port of the web entry point |
| `AREA_MAILPIT_PORT` | Compose | `8025` | loopback port of the Mailpit inbox |

Never put a real secret in `.env.example`. A pull request that reads a new
variable adds it to `.env.example` and to this table.

## 4. Run the server

```sh
cd server
go run ./cmd/area api                 # listens on :8080
AREA_HTTP_ADDR=:9090 go run ./cmd/area api   # another port
```

### Local accounts and confirmation mail

Set `AREA_DATABASE_URL` to enable accounts. Apply the migrations first with
`area migrate up` and the separate migrate role. With no runtime database URL,
the API can still serve health, version, discovery, and the API reference.

Docker Compose starts Mailpit for local confirmation mail. Open its inbox at
`http://127.0.0.1:8025`. For a server running outside Compose, start Mailpit
and bind it to loopback.
Start a separate `area worker` process, with `AREA_HTTP_ADDR=:8081` so it can
run alongside the API. Point the worker’s `AREA_SMTP_ADDR` at the SMTP port
(typically `127.0.0.1:1025`), use `area@example.test` as the sender and set
`AREA_SMTP_ALLOW_PLAINTEXT=true`.

Set `AREA_CONFIRMATION_KEY` to a secret generated with `openssl rand -base64 32`.
Keep the key stable across worker restarts and replicas. Rotate after pending
deliveries have expired. The bundled Compose stack provides a public fallback
key for Mailpit. In deployment, set your own key, use an authorized sender and a
relay that supports STARTTLS, and leave plaintext disabled.

The API queues each delivery in River in the same PostgreSQL transaction as
registration. The worker stores the hash before contacting SMTP. A code is
valid for 30 minutes from the first send attempt, and each retry keeps the same
code and expiry. The email displays the expiry in UTC. Read the six-digit code
in the inbox and submit it with the account email and registration password to
`POST /accounts/confirm`. Three incorrect codes with the correct password
invalidate the code. After the 30-minute window, register again to request a
replacement.

Each API process runs up to four concurrent password derivations and returns
HTTP 503 when all four slots are busy. Registration, confirmation and sign-in
each allow ten requests per minute per client address per API process. The
three endpoints can add up to 4,096 client and route combinations per minute
per process to bound the number of rate limit counters. HTTP 429 includes the number of
seconds to wait in `Retry-After`.

```sh
curl -X POST http://localhost:8080/accounts/confirm \
  -H 'Content-Type: application/json' \
  -d '{"email":"ada@example.test","code":"038451","password":"your registration password"}'
```

### Session transport

`POST /sessions` returns the opaque session token and expiry. Send it over HTTPS
as `Authorization: Bearer <token>` on protected requests. The server stores its
hash, and the token expires after 24 hours. Never place the token in URLs or
logs. Use `DELETE /sessions/current` to revoke the current session on logout.

- **Web** keeps the token in the session storage of the tab: a reload keeps the
  user signed in, a new tab or closing the tab requires sign-in again. Never use
  local storage, which every tab shares and which is kept for good.
- **Android** keeps the token in Expo SecureStore, isolated by server address and
  account. Clear it on logout or when the server rejects the session. On a server
  switch, use only the session stored for the selected server and account.

### Service authorization design

An AREA account and a provider connection are separate. A user first signs in
to AREA, then optionally authorizes each service. Restarting AREA does not
itself require the user to repeat provider consent: encrypted grants are stored
in PostgreSQL and the worker loads the workflow owner's grant when it needs it.
Provider expiry, revocation or a failed refresh can still require reconnection.

The web authorization-code flow is shared by the connectors:

1. An authenticated AREA session requests a service subscription with the
   configured return URL. AREA generates a random, single-use state, binds it
   to the session and service, and expires it after ten minutes. A separate
   browser proof is stored in a cookie; hashes, rather than the state and proof,
   are stored in the database.
2. AREA derives the PKCE verifier using the stable state key and sends its
   challenge to the provider. The provider redirects the browser to the AREA
   callback with a code and state. The callback validates the state, browser
   proof and session before exchanging the code.
3. AREA encrypts the resulting token before persistence using the separate
   token key. The worker retrieves the grant for the workflow owner and service;
   tokens are not passed as workflow parameters, outputs or River arguments.
   Row locks serialize concurrent refreshes. Permanent grant failures are
   recorded as `reconnect_required`; transient failures can be retried.

The callback uses a bounded exchange and database finalization even when the
browser disconnects. Provider issuance and PostgreSQL are separate systems: a
database failure after a provider issues a token can still prevent AREA from
storing it. Do not treat them as one atomic transaction. Android callback
handling is not implemented.

Gmail requests `gmail.readonly` and `gmail.send` with offline access. GitHub
requests `public_repo`. Slack requests `chat:write`, `channels:history` and
`groups:history` on rotating user tokens. The workspace and Slack user
identify a grant. AREA accounts connected to the same identity share the encrypted grant and its
refresh lock. Different Slack users or workspaces have separate grants. One
AREA account can currently connect one Slack workspace at a time.

### Gmail consent on the web

Enable the Gmail API in the Google Cloud project. Under **Google Auth Platform
→ Data Access**, include `https://www.googleapis.com/auth/gmail.readonly`
and `https://www.googleapis.com/auth/gmail.send`. Add the test account under
**Audience** if the external app is in testing. See the [Gmail scope list](https://developers.google.com/workspace/gmail/api/auth/scopes).

Configure the Google OAuth web client and register `AREA_GOOGLE_REDIRECT_URL`
as its callback. Set the client ID and secret, the exact allowed client return
URL, and two different stable keys generated with `openssl rand -base64 32`.
The API uses the state key for PKCE and the token key to encrypt grants. Keep
the token key stable across API instances and deployments. Key rotation is not
implemented yet, so changing it prevents access to previously stored grants.

The web client sends `PUT /subscriptions/gmail` with its Bearer session and
the configured `return_url`, then opens the returned authorization URL in a
browser on the same host as the API. The response sets an HttpOnly, Secure,
SameSite=Lax cookie for the callback. Opening consent in a separate window
keeps the original tab signed in. The callback adds an `oauth` result to
the configured return URL.

| Result | Meaning |
| --- | --- |
| `connected` | AREA stored the grant for background use. |
| `denied` | The user declined consent. |
| `insufficient_scope` | Google reported a partial grant. AREA consumes the single-use state and leaves the existing grant in place. |
| `reconnect_required` | Google did not provide the refresh token required by the worker. |

For a Gmail connection created before sending was added, choose **Services →
Reconnect Gmail** on the web and allow both permissions. A read-only grant
can still poll the inbox while a send fails with `reconnect_required`.
Reconnecting does not require disconnecting first. Declining a permission
does not revoke the existing Google project grant.

Android lists both reactions. Complete consent on the web. The connections module can
load and refresh a stored grant, serializing concurrent refreshes in PostgreSQL.
The worker polls enabled Gmail triggers every minute. See the
[Gmail reactions](workflow-execution.md#gmail-reactions) and the
[Gmail to GitHub to Slack test](workflow-execution.md#test-gmail-to-github-to-slack).

`GET /subscriptions` lists the signed-in user's stored service grants without
returning tokens. An `active` result means AREA has not detected a permanent
grant failure; it does not check live with the provider whether access has
since been revoked. A detected `invalid_grant` or an expired grant without a
refresh token is marked `reconnect_required`. Transient provider failures do
not change this status.
`DELETE /subscriptions/gmail` revokes the grant at Google and erases the stored
grant. If Google cannot confirm revocation, the endpoint fails and retains it
for a retry. Google revokes all scopes granted to the project for that Google
account, which can also affect other Google services using the same project.

### GitHub consent on the web

1. [Register a GitHub OAuth App](https://github.com/settings/applications/new)
   for AREA. With the default Compose port, set the homepage to
   `http://localhost:8000` and the authorization callback URL to
   `http://localhost:8000/api/oauth/github/callback`.
2. Copy the three `AREA_GITHUB_*` entries from `.env.example` into `.env`.
   Fill in the client ID and secret. Keep the existing `AREA_OAUTH_RETURN_URL`,
   `AREA_OAUTH_STATE_KEY` and `AREA_OAUTH_TOKEN_KEY` if Gmail is already set up.
   For a new installation, use the example return URL and run
   `openssl rand -base64 32` twice, once per key. Keep both keys stable.
3. Run `docker compose up -d --build api worker`. From the web origin, send
   `PUT /api/subscriptions/github` with the AREA Bearer session and
   `{"return_url":"http://localhost:8000/services"}`. Use the configured web
   port throughout. Open the returned `authorization_url` in the same browser
   so the callback receives its proof cookie.
4. Check for `oauth=connected` on return and an active `github` entry in
   `GET /api/subscriptions`. Denying access returns `oauth=denied`.
   Send `DELETE /api/subscriptions/github` and verify a `204` response and
   removal from the list. AREA [revokes the stored token](https://docs.github.com/en/rest/apps/oauth-applications#delete-an-app-token)
   individually. The OAuth App may still appear in GitHub's authorized apps.

The connector requests [`public_repo`](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps).
This scope allows writes to public repositories, including code. Use a dedicated
test account and public test repository. AREA also recognizes an existing
broader `repo` grant. It never requests that scope.

GitHub can issue a long-lived access token or an expiring pair. For a pair,
the connections module saves both rotated tokens on refresh. GitHub's
[`bad_refresh_token` error](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps#refreshing-an-access-token-with-a-refresh-token)
marks the connection as `reconnect_required` when AREA attempts a refresh.
Connecting GitHub alone does not create issues.

### Slack consent on the web

1. In the Slack app settings, add the callback configured in
   `AREA_SLACK_REDIRECT_URL`, for example
   `http://localhost:8000/api/oauth/slack/callback`. Enable PKCE and token
   rotation. Under **User Token Scopes**, add `chat:write` to post,
   `channels:history` to read public channels and `groups:history` to read
   private channels the member can access. Reinstall the app after changing
   scopes and reconnect existing posting-only grants. AREA requires all
   three permissions on new consent. A partial grant leaves the previous
   connection unchanged.
2. Set `AREA_SLACK_CLIENT_ID`, `AREA_SLACK_CLIENT_SECRET` and
   `AREA_SLACK_REDIRECT_URL` in `.env`. Reuse the existing OAuth return URL
   and stable state and token encryption keys. Rebuild and start the API and
   worker with `docker compose up -d --build migrate api worker`.
3. From the AREA web origin, start `PUT /api/subscriptions/slack` with an AREA
   Bearer session and the configured `return_url`. Open the returned URL in
   the same browser and authorize your Slack user. Check the redirect and
   `GET /api/subscriptions` for the connection status.

The `message.post` reaction takes a channel ID and a message. Slack sends it
as the authorized user, who must have access to the channel. The reaction
returns the channel ID and message timestamp. If several AREA accounts share
the same Slack identity, only the last account to disconnect revokes the
current access token through `auth.revoke`. The app stays installed. If Slack
cannot confirm revocation, AREA keeps the connection for a retry. A provider
response lost after sending requires a manual check of the channel before
trying again.

### Connect the services from the web client

Start the stack with `docker compose up -d --build --wait` and open
`http://localhost:8000/`.

1. Register on **Create account**, read the six-digit code in Mailpit
   (`http://127.0.0.1:8025`) and confirm, then sign in.
2. On **Services**, click the connect button of Gmail, GitHub or Slack, then
   the authorization link that appears. Consent opens in a new tab.
3. Come back to the first tab: it reads the connections again when it regains
   focus. Repeat for the other services.

Keep the first tab open: the session belongs to that tab, so the tab opened for
consent has none. The service grants stay stored. A service whose `AREA_*` variables are
empty answers `503` when you try to connect it.

Then follow the
[Gmail to GitHub to Slack test](workflow-execution.md#test-gmail-to-github-to-slack).

### Verify the OAuth implementation

Run the integration tests against a **disposable PostgreSQL 18 instance**. The
test URL must allow creating and deleting databases and roles; never use a
database containing real data. The tests skip database coverage when the
variable is absent. From `server/`:

```sh
export AREA_TEST_DATABASE_URL='postgres://postgres:password@localhost:55432/postgres?sslmode=disable'
go test -race -count=1 ./connectors/... ./internal/connections ./internal/api ./internal/platform/database
```

The tests use fake provider responses. They cover browser proof, single-use and
expired state, encrypted grants, refresh and reconnect status, concurrent
callback/disconnect and two AREA users with separate stored Gmail grants. The
two-user test verifies database isolation with a fake revoker; it does not
verify Google's project-wide revocation behavior or worker isolation.

For a real consent check, configure a Google web OAuth client, enable the Gmail
API, add the Google account as a test user when required, and register the exact
`AREA_GOOGLE_REDIRECT_URL`. Start Compose with the OAuth environment variables
set and sign in to a confirmed AREA account. In a browser on the same host as
the API, send an authenticated `PUT /api/subscriptions/gmail` with the exact
configured `return_url`, then open the returned authorization URL in that
browser. The client must preserve the browser proof cookie. After consent, the
callback redirects with `oauth=connected`; `GET /api/subscriptions` should list
Gmail without returning credentials. A consent denial returns `oauth=denied`.
Do not share authorization URLs, codes, cookies or token values as test evidence.

Use only a disposable Google account to test `DELETE /api/subscriptions/gmail`:
Google's project-wide revocation can affect other grants for that account. The
endpoint returns `204` on success; a subsequent list no longer contains Gmail.
Do not assume `active` verifies the grant live at Google. A successful consent
check alone does not verify a workflow run. TestDelegatedWorkflow exercises the worker with simulated providers and two accounts.

On an external Google OAuth application in Testing status, refresh tokens for
Gmail scopes expire after seven days. See [Google's token expiration rules](https://developers.google.com/identity/protocols/oauth2#expiration).

### Commands and endpoints

The `area` binary has one command per role:

| Command | Purpose |
| --- | --- |
| `area api` | serve the HTTP API |
| `area worker` | process River jobs and serve the worker health endpoint |
| `area migrate up` | apply the database schema as the migrate role (see [database](database.md)) |
| `area healthcheck` | call `/health` of the API or worker on `AREA_HTTP_ADDR`; exit 0 when it answers 200, or 503 with the `database` check `ok` (used by the container health check) |
| `area version` | print the version and commit |

Endpoints implemented today:

```sh
curl localhost:8080/health          # database, worker, providers; 503 when a required one fails (see health.md); empty without AREA_DATABASE_URL
curl localhost:8080/version         # {"commit":"…","version":"dev"}
curl localhost:8080/about.json      # caller address, server time, services
curl localhost:8080/services        # services, parameters and output keys
curl localhost:8080/openapi.json    # the API description served by the server
```

With accounts enabled, `POST /accounts`, `POST /accounts/confirm`,
`POST /sessions`, `GET /account`, and `DELETE /sessions/current` are also
available. Protected routes return `401` without a valid session. Signed-in
users can create, list, read, replace, enable and disable workflows
(`PATCH /workflows/{workflow_id}`) and read their runs (see
[workflow execution](workflow-execution.md)). Listing, connecting and
disconnecting services works for each of Gmail, GitHub and Slack that has its
OAuth variables set. `DELETE /workflows/{workflow_id}` is not implemented and
returns `501`.

The worker polls Gmail `message.received` and GitHub `issue.opened` when their
OAuth providers are configured. See the [GitHub issue workflow](github-issues.md)
for permissions, history, restart checks and comment delivery.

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
`AREA_API_URL`). The client has a home page with the server version, account
registration and confirmation, sign-in and sign-out, a services page where a
signed-in user connects and disconnects services, and a workflows page where
they build, edit, enable and disable workflows. It does not show the run
history yet: read it through the API. It is in English or French. The language
follows the browser until the user picks one, which the browser then
remembers.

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

To run the whole stack from the production images instead (Caddy, API,
worker and PostgreSQL), use Docker Compose:

```sh
docker compose up --build --wait   # web and API on http://localhost:8000
```

See [Run the stack with Docker Compose](building.md#run-the-stack-with-docker-compose).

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
`getHealth/200.json`, `getAccount/401.json` and `listServices/200.json`. The
web and Android tests list the services from that last one. Renaming a field or changing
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

### Service catalogue

`GET /services` and `GET /about.json` come from the descriptors in
[`server/connectors/`](../../server/connectors/connectors.go). Saved workflows
use their identifiers: never rename or reuse one. After a change, copy the
answer of `GET /services` to `api/fixtures/listServices/200.json`.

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
