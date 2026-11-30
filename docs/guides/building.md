# Building and running the images

AREA ships as two container images, built once per commit by CI and
published to GitHub Container Registry (GHCR):

| Image | Built from | Content |
| --- | --- | --- |
| `area-server` | [`server/Dockerfile`](../../server/Dockerfile), context `server/` | the static `area` binary on a distroless, non-root base. Runs `area api` by default. |
| `area-web` | [`web/Dockerfile`](../../web/Dockerfile), context: repository root | the web client's static files served by Caddy, which also forwards `/api` to the server |

The Android application is built in a container too, see the
[Android guide](android.md).

- [Build the server binary](#build-the-server-binary)
- [Build the images](#build-the-images)
- [Run the images together](#run-the-images-together)
- [Use the published images](#use-the-published-images)
- [What the images guarantee](#what-the-images-guarantee)

## Build the server binary

```sh
cd server
go build -o bin/area ./cmd/area
```

Release builds embed the version and commit, which `GET /version` and
`area version` report:

```sh
go build -o bin/area -ldflags "\
  -X github.com/eliottraguin/area/server/internal/platform/buildinfo.version=v1.2.0 \
  -X github.com/eliottraguin/area/server/internal/platform/buildinfo.commit=$(git rev-parse HEAD)" \
  ./cmd/area
```

`bin/` is git-ignored.

## Build the images

Requires Docker with BuildKit (the default since Docker 23).

```sh
# Server: context is server/
docker build -t area-server:local \
  --build-arg VERSION="$(git describe --tags --always)" \
  --build-arg COMMIT="$(git rev-parse HEAD)" \
  server/

# Web: context is the repository root (the web client uses packages/api-client)
docker build -t area-web:local -f web/Dockerfile .
```

| Build argument | Image | Default | Meaning |
| --- | --- | --- | --- |
| `VERSION` | `area-server` | `dev` | version reported by `/version` |
| `COMMIT` | `area-server` | `unknown` | commit reported by `/version` |

Neither image receives a secret at build time: `.dockerignore` excludes `.env`
files and keys, and configuration comes from the environment when the
container starts.

## Run the images together

The web container forwards `/api` to the host name `api` on port 8080
(`API_UPSTREAM`), so the server container must be called `api` on a shared
network:

```sh
docker network create area
docker run -d --name api --network area area-server:local
docker run -d --name web --network area -p 8000:80 area-web:local

curl localhost:8000/api/version     # through Caddy to the server
open http://localhost:8000          # the web client (xdg-open on Linux)
```

Container health, reported by `area healthcheck`:

```sh
docker inspect --format '{{.State.Health.Status}}' api    # healthy
```

Stop and clean up:

```sh
docker rm -f web api && docker network rm area
```

Runtime configuration, passed with `-e`:

| Variable | Container | Default |
| --- | --- | --- |
| `AREA_HTTP_ADDR` | `api` | `:8080` |
| `SITE_ADDRESS` | `web` | `:80`; a domain name makes Caddy obtain a TLS certificate |
| `API_UPSTREAM` | `web` | `api:8080` |

A Docker Compose file will replace these commands once the database and the
worker are added.

## Use the published images

Every commit merged into `main` publishes both images, tagged with the full
commit SHA, and moves the `main` tag to them (the daily security scan reads
it). A release `vX.Y.Z` adds the version as another tag to the same images
(they are not rebuilt).

```sh
docker pull ghcr.io/eliottraguin/area-server:<full commit sha>
docker pull ghcr.io/eliottraguin/area-server:v1.2.0
docker pull ghcr.io/eliottraguin/area-web:v1.2.0
```

To match a running server to its release, use the **commit**:

```sh
curl https://<host>/api/version
# {"version":"v1.1.0-3-g9f1731e","commit":"9f1731e0c2b5…"}
```

`version` is `git describe` at the time CI built the image, before the
release tag existed: it names the previous release and the distance from it
(a commit built after tagging shows the tag itself). `commit` is the
reliable identifier: it is the SHA tag of the image in GHCR and the commit
named in the GitHub release notes.

## What the images guarantee

- **Built once.** CI builds an image, scans it with Trivy (threshold in
  [dependency scanning](../security/dependency-scanning.md)), then pushes that
  exact image. A release only adds a tag.
- **Patched web server.** `area-web` rebuilds Caddy from source with patched
  dependencies when the official binary lags behind a security fix (the
  `--replace` lines of [`web/Dockerfile`](../../web/Dockerfile)).
- **Traceable.** Deployments use commit SHA or version tags, never a moving
  tag (`main` only serves the security scan). The OCI labels
  `org.opencontainers.image.revision`, `.version` and `.source` are set.
- **No secret inside.** `.dockerignore` excludes `.env` files and keys, and
  configuration is read from the environment at start-up.
- **Non-root.** `area-server` runs as `nonroot` on a distroless base with no shell.
