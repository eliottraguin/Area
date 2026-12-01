# syntax=docker/dockerfile:1
# area-server: one image, started as `area api` or `area worker`.
# Build context: server/. No .env or secret is ever copied (see .dockerignore).

FROM golang:1.26.11-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w \
        -X github.com/eliottraguin/area/server/internal/platform/buildinfo.version=${VERSION} \
        -X github.com/eliottraguin/area/server/internal/platform/buildinfo.commit=${COMMIT}" \
      -o /out/area ./cmd/area

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/area /usr/local/bin/area
USER nonroot:nonroot
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s --retries=3 CMD ["area", "healthcheck"]
ENTRYPOINT ["area"]
CMD ["api"]
