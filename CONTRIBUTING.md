# Contributing to AREA

How we work on this repository: branches, commits, checks, and the rules for
changing the API, the server's modules and the dependencies. To set up a
machine first, see the [development guide](docs/guides/development.md).

- [Workflow](#workflow)
- [Commit messages](#commit-messages)
- [Git hooks](#git-hooks)
- [Before opening a pull request](#before-opening-a-pull-request)
- [Changing the API](#changing-the-api)
- [Adding a server module](#adding-a-server-module)
- [Dependencies](#dependencies)
- [Secrets and configuration](#secrets-and-configuration)
- [Recording a decision](#recording-a-decision)

## Workflow

1. Branch from an up-to-date `main`, named `<type>/<topic>` with the commit
   types below: `feat/github-connector`, `fix/health-timeout`, `docs/adr-queue`.
2. Commit in small steps that each make sense on their own.
3. Push and open a pull request to `main`. CI runs on it; the **CI result**
   check must be green.
4. Another member reviews it. The author explains their change, the history
   supports that explanation.
5. Merge. Every merge publishes the images (see the [CI/CD guide](docs/guides/ci-cd.md)).

Never push directly to `main`.

## Commit messages

We follow [Conventional Commits](https://www.conventionalcommits.org/). The
release changelog is generated from them, and the `commit-msg` hook rejects
other formats.

```text
<type>(<optional scope>): <what the commit does, imperative, lower case>
```

| Type | For |
| --- | --- |
| `feat` | a feature visible to users or clients |
| `fix` | a bug fix |
| `perf` | a performance improvement |
| `refactor` | a code change that neither fixes a bug nor adds a feature |
| `test` | tests only |
| `docs` | documentation only |
| `build` | build system, Dockerfiles, dependencies |
| `ci` | GitHub Actions workflows |
| `chore` | anything else (tooling, configuration) |
| `style` | formatting only |
| `revert` | reverts a previous commit |

Scopes we use: `api`, `server`, `web`, `mobile`, `docker`, `release`,
`security`, `hooks`, `adr`… Add `!` after the type for a breaking change:
`feat(api)!: remove the legacy version field`.

## Git hooks

`pnpm install` installs them with [lefthook](https://github.com/evilmartians/lefthook)
([`lefthook.yml`](lefthook.yml)):

| Hook | Runs |
| --- | --- |
| `pre-commit` | gitleaks on staged changes, `gofmt` on staged Go files (re-staged automatically), Spectral when `api/openapi.yaml` changes, oxlint and ESLint on staged web and mobile files |
| `commit-msg` | the Conventional Commits check |

gitleaks uses your installed binary if there is one, otherwise it is compiled
once through Go. `LEFTHOOK=0 git commit …` skips the hooks, but CI runs the
same checks and will fail instead.

If gitleaks flags a real secret, do not commit it. If one was already pushed,
revoke it first: removing it from the history does not make it secret again.

## Before opening a pull request

```sh
pnpm lint && pnpm typecheck && pnpm test
cd server && golangci-lint run && go test -count=1 -race ./...
```

The web client also has a browser test, run by hand and not in CI. It simulates
the API. Install its browser once, then run it:

```sh
pnpm --filter @area/web exec playwright install chromium
pnpm --filter @area/web test:e2e
```

Add tests for the behaviour you change, success and failure paths. Update the
documentation in the same pull request when a command, a variable or a
behaviour changes.

## Changing the API

The contract [`api/openapi.yaml`](api/openapi.yaml) is written **before** the
code, so the clients can start as soon as it is merged.

1. **Contract.** Edit `api/openapi.yaml` and check it with `pnpm lint:api`.
   Open a pull request with the contract and the regenerated code (step 2),
   and get it reviewed by someone working on the clients.
2. **Generate.** Run `go generate ./...` in `server/` and `pnpm generate` at
   the root. Commit both generated files; CI fails if they are stale.
3. **Implement.** The generated `StrictServerInterface` gains a method; the
   server does not compile until `internal/api` implements it.
4. **Contract test.** Add the success and error cases to
   [`server/internal/api/contract_test.go`](server/internal/api/contract_test.go).
   The test fails for any operation without a case, and for any response the
   description does not allow.
   A new operation is public only if it declares `security: []`; otherwise
   the server asks for a session.
5. **Fixtures.** Add or update the responses the clients need in
   [`api/fixtures/`](api/fixtures/) (see
   [fixtures](docs/guides/development.md#fixtures)).
6. **Clients.** The generated TypeScript types change; `pnpm typecheck` shows
   where the web and mobile code must follow.

**Breaking changes** (removing an operation, a field or a status, adding a
required parameter…) fail the *Contract breaking changes* job. Prefer an
additive change. If the break is agreed with the client owners, add the
`api:breaking` label to the pull request.

## Adding a server module

Business modules live in `server/internal/<module>/` (identity, connections,
catalog, workflows, engine, hooks, admin, privacy). The root package of a
module is its port: other modules import it, never its sub-packages.

The linter enforces this. When you create a module with internal
sub-packages, add a rule to [`server/.golangci.yml`](server/.golangci.yml),
following `connections-owns-tokens`:

```yaml
workflows-owns-its-storage:
  files:
    - "$all"
    - "!**/internal/workflows/**"
  deny:
    - pkg: github.com/eliottraguin/area/server/internal/workflows/store
      desc: only the workflows module reads its tables; use the workflows port
```

Log with `log/slog` only: the `log` package and `fmt.Print*` are rejected, so
every log line goes through the shared handler that redacts secrets.

## Dependencies

- **Go:** `go get <module>@<version>` in `server/`, then `go mod tidy`.
- **JavaScript:** `pnpm --filter @area/<web|mobile|api-client> add <package>`.
  For the mobile app, prefer `pnpm --filter @area/mobile exec expo install <package>`,
  which picks the version compatible with our Expo SDK.
- Commit the lockfile (`go.sum`, `pnpm-lock.yaml`) with the change.
- A dependency that needs an install script must be listed under
  `allowBuilds` in [`pnpm-workspace.yaml`](pnpm-workspace.yaml), with a
  comment saying why.
- CI blocks known vulnerabilities above the threshold. If one cannot be fixed
  yet, record it as described in
  [dependency scanning](docs/security/dependency-scanning.md#accepting-a-finding).

## Secrets and configuration

- No secret in the repository, an image or a log. Configuration comes from the
  environment.
- A change that reads a new variable adds it to [`.env.example`](.env.example)
  with a harmless placeholder, and to the table in the
  [development guide](docs/guides/development.md#3-configuration).
- CI secrets are repository secrets, managed by the repository owner.

## Recording a decision

Significant technical decisions are recorded as ADRs in [`docs/adr/`](docs/adr/),
from [`template.md`](docs/adr/template.md), numbered in sequence. A decision
that replaces an older one marks the older ADR as superseded.
