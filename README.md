# AREA

[![CI](https://github.com/eliottraguin/Area/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/eliottraguin/Area/actions/workflows/ci.yml?query=branch%3Amain)

AREA is an automation platform: users connect services (GitHub, Gmail…) and
build workflows where an **Action** in one service triggers **REActions** in
others, without any client being open. It is made of an application server,
a web client and an Android client, sharing one API contract.

> Epitech project. This repository is mirrored to the Epitech organisation.

**Android app:** [latest main build (`area-latest.apk`)](https://github.com/eliottraguin/Area/releases/download/android-latest/area-latest.apk)
· [versioned releases](https://github.com/eliottraguin/Area/releases) ·
[install guide](docs/guides/android.md#install-it)

## Status

Early stage. Available today:

- the API contract of the MVP (accounts, sessions, services, subscriptions,
  workflows, runs), served with a browsable reference on `/docs`, with example
  responses for the clients; health, version, service discovery, and the local
  account and session API are available. Service discovery answers with the
  Gmail, GitHub and Slack catalogue. [Configure PostgreSQL and confirmation
  mail](docs/guides/development.md#local-accounts-and-confirmation-mail) to
  enable local accounts;
- the Go server, the React web client and the Expo Android client, wired to
  the generated API client;
- CI, container images, releases with the APK, and security scanning.

The architecture and its roadmap are in the
[architecture choice](docs/technical_choices/architecture-choice.md).

## Quick start

Requirements: Go, Node.js 26, pnpm and Docker. Exact versions and
installation steps are in the [development guide](docs/guides/development.md#1-prerequisites).

```sh
git clone git@github.com:eliottraguin/Area.git && cd Area
pnpm install                            # dependencies + git hooks

cd server && go run ./cmd/area api      # API on http://localhost:8080
pnpm --filter @area/web dev             # web on http://localhost:5173 (other terminal)
pnpm --filter @area/mobile start        # mobile with Expo (other terminal)
```

Check that the server answers:

```sh
curl localhost:8080/version
```

Run the whole stack (Caddy, API, worker, PostgreSQL) from the production
images instead:

```sh
cp .env.example .env                    # then replace the change-me passwords
docker compose up --build --wait        # migrations first, then api, worker and web
```

| URL | What |
| --- | --- |
| http://localhost:8000 | web client |
| http://localhost:8000/api/health | API, through Caddy |
| http://10.0.2.2:8000/api | same API from the Android emulator |

If startup fails, `docker compose logs migrate` shows why. Details are in
[Run the stack with Docker Compose](docs/guides/building.md#run-the-stack-with-docker-compose).

## Common commands

| Task | Command |
| --- | --- |
| Lint everything | `pnpm lint` and `golangci-lint run` in `server/` |
| Type check the clients | `pnpm typecheck` |
| Run the tests | `pnpm test` and `go test -count=1 -race ./...` in `server/` |
| Build the clients | `pnpm build` |
| Regenerate code from the contract | `go generate ./...` in `server/` and `pnpm generate` |
| Build the Android APK | `docker build -f mobile/android.Dockerfile --target apk --output type=local,dest=dist .` |
| Publish a release | `git tag -a vX.Y.Z -m vX.Y.Z && git push origin vX.Y.Z` |

## Repository layout

| Path | Content |
| --- | --- |
| [`api/openapi.yaml`](api/openapi.yaml) | the API contract, written before the code; server and client code are generated from it |
| [`server/`](server/) | Go application server (`area api`, `area worker`, `area migrate up`) |
| [`web/`](web/) | React (Vite) web client, served by Caddy in the `area-web` image |
| [`mobile/`](mobile/) | Expo Android client |
| [`api/fixtures/`](api/fixtures/) | example responses for client development, checked against the contract |
| [`packages/api-client/`](packages/api-client/) | TypeScript client generated from the contract, shared by both clients |
| [`packages/i18n/`](packages/i18n/) | English and French catalogs, shared by both clients |
| [`docs/`](docs/) | guides, architecture decisions, technical choices, security notes |
| [`benchmarks/`](benchmarks/) | proofs of concept behind the technical choices |
| [`.github/`](.github/) | CI/CD workflows and Dependabot |

## Documentation

| Document | Read it to |
| --- | --- |
| [Development guide](docs/guides/development.md) | set up a machine, configure, run each part, run the checks |
| [Building and running the images](docs/guides/building.md) | build the server binary and the images, run them, use the published ones |
| [Android guide](docs/guides/android.md) | build, sign, install and check the APK |
| [CI/CD guide](docs/guides/ci-cd.md) | understand the pipeline, publish a release, fix a failing job |
| [Deployment guide](docs/guides/deployment.md) | prepare the VPS, deploy a published version, check it |
| [Contributing](CONTRIBUTING.md) | branches, commits, hooks, API changes, dependencies |
| [Dependency scanning](docs/security/dependency-scanning.md) | thresholds, reports, accepted findings |
| [Architecture choice](docs/technical_choices/architecture-choice.md) | the overall design and why |
| [Architecture decision records](docs/adr/) | each technical decision and its alternatives |
