# Area

[![CI](https://github.com/eliottraguin/Area/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/eliottraguin/Area/actions/workflows/ci.yml?query=branch%3Amain)

Mirror Project Epitech Area

## Repository layout

| Path | Content |
| --- | --- |
| `api/openapi.yaml` | The API contract. Written first; server and client code are generated from it. |
| `server/` | Go application server (`area api`, later `area worker`). |
| `web/` | React (Vite) web client, served by Caddy in the `area-web` image. |
| `mobile/` | Expo Android client. |
| `packages/api-client/` | TypeScript client generated from the contract, shared by both clients. |
| `docs/` | ADRs, technical choices, security notes. |

## Getting started

Requirements: Go (version in `server/go.mod`, fetched automatically by the Go
toolchain), Node.js 26 (`.nvmrc`), pnpm (`npm i -g pnpm`; version
in `package.json`), Docker. `nix develop` provides all of them.

```sh
pnpm install            # JavaScript dependencies + git hooks (lefthook)
cd server && go run ./cmd/area api   # API on :8080
pnpm --filter @area/web dev          # web client, proxies /api to :8080
```

## Changing the API

1. Edit `api/openapi.yaml` and open a pull request with the contract alone.
2. Regenerate: `go generate ./...` in `server/`, then `pnpm generate`. Commit the generated files.
3. Implement the new `StrictServerInterface` method; the build fails until you do.
4. Add a case to `server/internal/api/contract_test.go`: the test fails for any operation without one.

A change that breaks existing clients fails CI until the pull request gets the `api:breaking` label.

## Continuous integration

Every pull request and every push to `main` runs [`ci.yml`](.github/workflows/ci.yml):

| Job | What it checks |
| --- | --- |
| Contract | Spectral lint of the description; generated Go and TypeScript code is up to date |
| Contract breaking changes | `oasdiff` against the base branch (pull requests) |
| Server | `golangci-lint` (module boundaries with `depguard`), tests with `-race` including the OpenAPI contract test, build |
| Web client / Mobile client | lint, type check, tests, build (`vite build`, `expo export`) |
| Secret scan | `gitleaks` over the full history |
| Dependencies | `govulncheck`, `pnpm audit` (see [dependency scanning](docs/security/dependency-scanning.md)) |
| Android APK | built in [`mobile/android.Dockerfile`](mobile/android.Dockerfile) when the mobile app changes |
| Images | `area-server` and `area-web` built once, scanned with Trivy, and on `main` pushed to GHCR tagged with the commit SHA |
| CI result | single status to require in branch protection |

Images: `ghcr.io/eliottraguin/area-server:<commit sha>` and `ghcr.io/eliottraguin/area-web:<commit sha>`.

### Releases

```sh
git tag -a v1.2.0 -m "v1.2.0" && git push origin v1.2.0
```

[`release.yml`](.github/workflows/release.yml) re-tags the images CI built for
that commit as `v1.2.0` (no rebuild), builds the APK, and publishes a GitHub
release with the changelog since the previous tag (`git cliff --unreleased`
previews it). Commit messages follow Conventional Commits; the `commit-msg`
hook enforces it.

The APK is signed with the release keystore when the repository secrets
`ANDROID_KEYSTORE_BASE64`, `ANDROID_STORE_PASSWORD`, `ANDROID_KEY_ALIAS` and
`ANDROID_KEY_PASSWORD` are set, with the debug key otherwise. Build it locally:

```sh
docker build -f mobile/android.Dockerfile --target apk --output type=local,dest=dist .
```

### Git hooks

Installed by `pnpm install`: `gitleaks` on staged changes, `gofmt`, linters on
staged files, and the commit message format. CI runs the same checks, so
skipping a hook (`LEFTHOOK=0`) only delays the failure.
