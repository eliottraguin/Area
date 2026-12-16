# Google sign-in and account linking

AREA accepts a Google identity as proof of who is signing in. The API issues
the same 24-hour opaque session as password sign-in. Google sign-in requests
only `openid email`. Access to Gmail and other services requires separate
connector consent.

The [HTTP contract](../../api/openapi.yaml) and the [TypeScript client types](../../packages/api-client/src/schema.gen.ts)
cover web and native sign-in. The production screens belong to
[#122](https://github.com/eliottraguin/Area/issues/122) and
[#43](https://github.com/eliottraguin/Area/issues/43). The browser check below
runs with a test-only client.

## Configure an API deployment

Leave all six `AREA_OIDC_*` settings empty to disable Google sign-in. Password
sign-in stays available. A database-backed API rejects an incomplete
configuration at startup. The worker and migration roles need none of these
settings.

1. In [Google Cloud](https://developers.google.com/identity/openid-connect/openid-connect),
   configure a consent screen and a **Web application** OAuth client for
   AREA sign-in. Add test users if the app is in testing. Google always
   returns to the API, including when Android starts the flow.
2. Register the exact Google redirect URI for the deployment. Keep the
   scheme, host, port and path identical. Omit query parameters, fragments
   and trailing slashes.
3. Set the six variables in the private environment file. Generate a
   dedicated key with `openssl rand -base64 32`. Share it across API replicas.
   Changing the key invalidates in-flight Google exchanges.
4. Apply migrations before restarting the API. Check the optional
   `provider:google-oidc` entry in [health](health.md). It checks discovery
   availability. Only a completed sign-in verifies the client credentials.

| API variable | Example or source |
| --- | --- |
| `AREA_OIDC_GOOGLE_CLIENT_ID` | Google web client ID |
| `AREA_OIDC_GOOGLE_CLIENT_SECRET` | Secret of the same client |
| `AREA_OIDC_GOOGLE_REDIRECT_URL` | `https://area.example/api/oidc/google/callback` |
| `AREA_OIDC_WEB_RETURN_URL` | `https://area.example/auth/callback` served by the web client |
| `AREA_OIDC_NATIVE_RETURN_URL` | `area://oauth/callback` |
| `AREA_OIDC_STATE_KEY` | 32 random bytes in standard base64 |

For local Compose on port 8000, use
`http://localhost:8000/api/oidc/google/callback`. Caddy strips `/api` and
sets the forwarded scheme. Enable `AREA_TRUST_PROXY_HEADERS` only behind that
trusted proxy. For a direct local API on port 8080, use
`http://localhost:8080/oidc/google/callback` with proxy trust disabled.
HTTPS is required outside loopback. On a device, use an HTTPS origin the
system browser can actually reach.

Migration 00025 keeps `external_identities.provider` as the issuer column.
Before upgrading a database with manually populated identities, check for
legacy labels (`google` or `accounts.google.com`) and duplicate user/provider
pairs. The migration stops on these rows. Verify their provenance and
ownership before normalizing any issuer to `https://accounts.google.com`.
Never infer ownership from an email match.

## Add a provider

Copy the [Google folder](../../server/internal/identity/oidcproviders/google)
to `server/internal/identity/oidcproviders/<id>/`. Use a lowercase letter
followed by up to 62 lowercase letters, digits or hyphens. The folder name
selects the provider in both `/oidc/<id>/` and `/account/identities/<id>/start`.

1. In `provider.json`, set the exact HTTPS issuer, authorization endpoint,
   token endpoint and JWKS URI from the provider's metadata. Remove `prompt`
   if the provider should use its default. Each issuer must be unique.
2. Rebuild the server. Go embeds every `*/provider.json` at compile time.
   Keep credentials out of these files.
3. For an ID of `example`, set `AREA_OIDC_EXAMPLE_CLIENT_ID`,
   `AREA_OIDC_EXAMPLE_CLIENT_SECRET` and `AREA_OIDC_EXAMPLE_REDIRECT_URL`.
   Replace hyphens with underscores in variable names. Register the callback
   ending in `/oidc/example/callback` with the same proxy rules as Google.
   With Compose, put these three new variables in the private `.env.oidc`
   file next to `compose.yaml`. Keep the shared settings in the existing
   environment. Recreate the API and check `provider:example-oidc`.
4. Exercise sign-in and linking with a test account. An unconfigured provider
   returns 503. Disabling a provider or changing its callback invalidates
   outstanding codes and proofs for that provider.

The shared adapter expects one fixed issuer, RS256, S256 PKCE, client
credentials in the token request body and the `openid email` scopes.
New accounts require a verified email claim. Check these requirements before
adding a provider. Dynamic issuers and custom claim mappings require adapter
work. The client must also expose a way to select the provider.

## Client flow

Use the paths below relative to the API base. Through Caddy that base ends
in `/api`. Keep the selected API origin for the entire flow, even if the
user changes servers on Android.

1. Generate a fresh [PKCE verifier](https://www.rfc-editor.org/rfc/rfc7636.html)
   from 32 random bytes, encoded as unpadded base64url. Store it privately
   for this attempt. Compute `code_challenge = BASE64URL(SHA256(verifier))`.
2. Send `POST /oidc/google/start` with `client` (`web` or `native`) and
   `code_challenge`. To link from an existing account, use
   `POST /account/identities/google/start` with the same body and a recent
   AREA Bearer session.
3. Open `authorization_url` in the same browser tab or the native system
   browser. The URL points to the API and works once. The API sets a
   per-attempt Secure, HttpOnly, SameSite=Lax cookie, then redirects to
   Google. It uses a separate S256 verifier for Google's code exchange.
4. Google calls `GET /oidc/google/callback`. The API validates the exact
   callback, browser binding and single-use state before contacting Google.
   It verifies the signed ID token, issuer, audience, authorized party,
   expiry, subject and nonce. A valid cancellation returns
   `?error=access_denied`. An invalid callback fails locally.
5. On the exact configured return URI, read the single-use AREA `code`.
   Remove it from browser history immediately. Send `POST /oidc/exchange`
   with `code` and `code_verifier` within 60 seconds. Keep the verifier
   until the decision below is complete. Reject unsolicited returns.
6. Act on the response. Clear temporary state on completion, cancellation,
   timeout or server switch. Keep URLs, headers, proofs and tokens out of
   logs, analytics and error reports.

| Exchange status | Client action |
| --- | --- |
| `authenticated` | Use `session` exactly like the response from `POST /sessions`. |
| `account_choice_required` | Offer account creation or sign-in to an existing account. Show the verified email. |
| `account_link_required` | Require an authenticated account and an explicit link confirmation. Registration is unavailable. |

Both decision responses include `email`, `proof` and `expires_at`. A proof
lasts five minutes. Each decision sends `proof` and the original
`code_verifier` in a JSON body.

- **Create** with `POST /oidc/register`. A verified, free address is
  required. The account, external identity and session commit atomically.
  The response is `201` with the session. This account has no password.
- **Link** with `POST /account/identities` and a Bearer session less than
  five minutes old. Show both identities and ask the user to confirm.
  A link started from an authenticated account requires that same session
  at confirmation. If it becomes stale, authenticate again and restart
  that link. For an anonymous choice, sign in with `POST /sessions` before
  confirming. A successful link returns `204` and keeps the current session.
- **Sign out** with `DELETE /sessions/current`. Discard the local token.
  A subsequent `GET /account` with the revoked token returns `401`.
  Google browser sessions are independent.

## Account ownership and conflicts

AREA resolves an existing identity by [issuer and subject](https://openid.net/specs/openid-connect-core-1_0.html#ClaimStability).
A changed Google email leaves the AREA account and primary address intact.
An email match alone never signs someone in or links accounts.

For example, someone with an existing Yahoo login can choose **I already
have an account**, sign in with their Yahoo address and AREA password, and
confirm their Google identity. Both methods then open the same user ID,
workflows and connections. Only the primary address is reserved. A later
password registration with the secondary Gmail address can create a
different account. Google still opens the original Yahoo account.

| Situation | Outcome |
| --- | --- |
| Unknown identity claims an existing primary address, including a pending account | Require authentication to that account. Complete pending confirmation first. |
| New identity has no verified address | `400 oidc_email_unverified` |
| Another user owns the identity or the proposed address | `409 identity_already_linked` when linking. Both accounts stay intact. |
| The account already has a different Google identity | `409 provider_already_linked` |
| Same identity already linked to this account | A fresh confirmation succeeds idempotently. Replaying a spent proof fails. |
| Address taken after a creation choice | `409 account_link_required` |
| Disabled account or revoked session | `401` |
| Valid session at least five minutes old | `403 reauthentication_required` |
| Wrong verifier, expired or reused ticket | `400`. Start a new attempt. |

Each identity belongs to one user. Each user can link one identity per
issuer. Account merging, moving identities and unlinking are outside this
flow.

## Verification

Use a disposable PostgreSQL 18 instance as described in the
[database guide](database.md). Export `AREA_TEST_DATABASE_URL` for a test
superuser allowed to create roles and databases. The integration tests
skip without it. From the repository root, install the workspace packages
and the browser, then run the checks.

```sh
pnpm install --frozen-lockfile
pnpm --filter @area/web exec playwright install chromium
cd server
AREA_TEST_OIDC_BROWSER=1 go test -count=1 -race -v \
  -run 'OIDC|GoogleVerification|ConcurrentLinks' ./cmd/area ./internal/identity/... ./internal/api
```

- [Chromium](../../server/internal/api/oidc_browser_test.go) uses a local
  provider and a [test client](../../server/internal/api/testdata/oidc-browser.mjs).
  Check first sign-in, a rejected callback, return to the same user,
  the Yahoo link and logout.
- [HTTP and PostgreSQL](../../server/internal/api/oidc_integration_test.go)
  cover the native redirect and verifier exchange, collisions, replay,
  session expiry, rollback and disabled users.
- [Google adapter](../../server/internal/identity/oidcproviders/provider_test.go)
  verifies locally signed ID tokens and rotating JWKS keys.
- [Concurrent linking](../../server/internal/identity/oidc_integration_test.go)
  exercises the runtime database role. Only one owner can win.

For a live check, use a configured Google test account and a client serving
the registered web return page. Compare the account IDs before and after a
second sign-in, verify unchanged subscriptions and check the revoked session.
Record only the pass/fail results and HTTP statuses.
