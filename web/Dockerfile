# syntax=docker/dockerfile:1
# area-web: the static build served by Caddy, which also reverse-proxies /api.
# Build context: repository root (the web client depends on packages/).

FROM node:26-trixie-slim AS build
WORKDIR /src
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN npm install --global "$(node -p "require('./package.json').packageManager")"
COPY packages/api-client/package.json packages/api-client/
COPY packages/i18n/package.json packages/i18n/
COPY web/package.json web/
COPY mobile/package.json mobile/
RUN --mount=type=cache,id=pnpm-store,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --ignore-scripts --filter "@area/web..."
COPY packages/api-client packages/api-client
COPY packages/i18n packages/i18n
COPY web web
# The web tests are type-checked with the build and import these responses.
COPY api/fixtures api/fixtures
RUN pnpm --filter @area/web run build


FROM caddy:2-builder-alpine AS caddy
RUN xcaddy build --output /usr/bin/caddy \
      --replace golang.org/x/net=golang.org/x/net@v0.65.0 \
      --replace github.com/klauspost/compress=github.com/klauspost/compress@v1.20.2

FROM caddy:2-alpine
# The build cache keeps the upgrade layer: naming the fixed version of busybox
# (CVE-2026-38754, CVE-2026-124747) runs it again, and fails the build if it
# is not available.
RUN apk upgrade --no-cache && apk add --no-cache 'busybox>=1.37.0-r35'
COPY --from=caddy /usr/bin/caddy /usr/bin/caddy
COPY web/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /src/web/dist /srv
