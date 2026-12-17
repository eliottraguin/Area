# Health checks

`GET /health` (`/api/health` through Caddy) tells an operator which dependency
is failing. It answers within one second, even when a dependency hangs. This is
the SYS-HEALTH feature (#34).

## What it reports

Each check runs in parallel with its own 800 ms timeout
([`health.DefaultTimeout`](../../server/internal/platform/health/health.go)).

| Check | Required | How | Fails with |
| --- | --- | --- | --- |
| `database` | yes | `Ping` on the API's PostgreSQL pool | `unavailable`, `timeout` |
| `worker` | yes | Age of the single `worker_heartbeat` row. A running worker rewrites it every 5 s; an age over 15 s (3 missed beats) means nothing works the queue, so hooks and workflows stop | `stale`, `unavailable`, `timeout` |
| `provider:google-oidc` | no | Google discovery document when [Google sign-in](oidc.md) is enabled. Password sign-in remains available during an outage. | `unavailable`, `timeout` |
| `provider:<service>` | no | `GET` on Google's OpenID discovery document for `gmail` or the [GitHub rate limit endpoint](https://docs.github.com/en/rest/rate-limit/rate-limit) for `github`. No redirects followed. Listed only when the provider is configured | `unavailable`, `timeout` |

- **200** with `"status": "ok"` when every required check passes. **503** with
  `"status": "failing"` otherwise.
- A failing optional check is reported with `"status": "failing"`, but the
  answer stays 200. An identity provider outage only blocks sign-in and
  connecting that service: workflows that already hold a token keep running.
- `error` is one of `timeout`, `stale` and `unavailable`, never the
  underlying error. The answer contains no connection string, address or
  stack trace.
- The worker's age is computed by PostgreSQL (`now() - beat_at`). The clocks
  of the `api` and `worker` containers do not matter.
- `/health` needs no session. Each provider is therefore fetched at most once
  every 30 s, whatever the request rate, so the endpoint cannot be used to
  flood a third party. Concurrent requests share one probe. A probe outlives
  the request that started it, so a client that gives up early does not record
  a false timeout.
- The `api` container health check (`area healthcheck`) calls this endpoint
  but only fails with the database: a 503 whose `database` check is `ok`
  still counts as healthy. A stopped worker does not hold back `web`, which
  waits for a healthy `api`, and restarting `api` would not fix it anyway.
  The post-deployment check reads `/api/health` itself, so a stopped worker
  still fails a deployment.
- Without `AREA_DATABASE_URL` (the image run on its own, or `area api` in
  development without a database), the server has no dependency to check:
  `/health` answers 200 with an empty `checks` list and cannot name a
  failure.

The worker serves its own `/health` on `:8081` (never published). It only pings
PostgreSQL, for its container health check.

Code: [`health`](../../server/internal/platform/health/health.go),
[heartbeat](../../server/internal/worker/heartbeat.go),
[the list of checks](../../server/cmd/area/main.go) (`healthChecks`).

## Reproduce the failures

[`scripts/health-faults.sh`](../../scripts/health-faults.sh) injects each
failure into the Compose stack and checks the answer: the HTTP status, the
state of each check, a time under one second, and whether the `api`
container health check passes. It then prints the results as a table. CI runs it in the `Compose stack` job and adds the table
to the job summary.

```sh
cp .env.example .env    # once
scripts/health-faults.sh
```

It runs its own Compose project (`area-health-faults`) and deletes it,
volume included, when it ends. That project publishes `web` on a random
local port and does not publish Mailpit, so a stack you started yourself
keeps running alongside it.
The script tests the identity provider only when one is configured in `.env`.
It makes the provider unreachable by giving `api` a proxy that drops packets
(`HTTPS_PROXY: http://10.255.255.1:3128`).

One failure by hand, on a running stack:

```sh
docker compose stop worker; sleep 16
curl -sS -w '\nHTTP %{http_code} in %{time_total}s\n' localhost:8000/api/health   # worker stale, 503
docker compose start worker
```

## Observed results

Measured on 2026-12-11 with `curl` through Caddy, on a local Compose stack with
Gmail OAuth configured:

| Injected failure | HTTP | database | worker | provider:gmail | Elapsed |
| --- | --- | --- | --- | --- | --- |
| none (baseline) | 200 | ok | ok | ok | 3 ms |
| `db` stopped | 503 | failing, unavailable | failing, unavailable | ok | 31 ms |
| `db` started again | 200 | ok | ok | ok | 3 ms |
| `db` paused (hangs) | 503 | failing, timeout (801 ms) | failing, timeout (801 ms) | ok | 803 ms |
| `db` unpaused | 200 | ok | ok | ok | 7 ms |
| `worker` stopped, 16 s later | 503 | ok | failing, stale | ok | 3 ms |
| `worker` started again | 200 | ok | ok | ok | 3 ms |
| provider unreachable, first probe | 200 | ok | ok | failing, timeout (800 ms) | 804 ms |
| provider unreachable, cached | 200 | ok | ok | failing, timeout | 3 ms |
| provider restored, first probe | 200 | ok | ok | ok (90 ms) | 94 ms |

No answer contained a connection string, an address or a stack trace. A
search of the complete service logs for the disposable database passwords
and OAuth client secret found no match.
