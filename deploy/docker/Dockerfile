# Build context: repository root.
#   docker build -f deploy/docker/Dockerfile -t analytics-mlz-no .
#
# `--target demo` builds the public demo instead (make docker-demo): the same server with a
# database seeded during the build by this commit's code, opened read-only with DEMO=1.
#
# The dashboard (apps/web) is built here and embedded in the binary, so the image serves it on
# the same origin as /api. Production still serves it from Firebase Hosting in front.
#
# Base images are pinned by digest (Dependabot keeps them current). Litestream comes from its
# official image, so its binary is verified by digest too. The DB-IP database is the one thing
# fetched over the network at build time; DBIP_MONTH pins which monthly file, and the build log
# prints its SHA-256.

# Build stages run on the host platform and cross-compile (pure Go, no CGO). Running the Go
# toolchain under amd64 emulation on Apple Silicon crashes, and native builds are much faster.
# The dashboard build is the same for every target platform, so it runs once, natively.
FROM --platform=$BUILDPLATFORM oven/bun:1.4.5-alpine@sha256:da816670775f4c2b4e990b6b1847cf5540dcdc721a42033dd331ce7a88ba6a3b AS web
# Host for the tracking snippet on the dashboard's "Tracking code" page; empty = the dashboard's own origin.
ARG TRACKER_ORIGIN=""
# The address the dashboard is served at, for the link preview's picture; empty = a relative URL.
ARG SITE_URL=""
WORKDIR /src
COPY package.json bun.lock ./
COPY apps/web/package.json apps/web/
COPY apps/tracker/package.json apps/tracker/
RUN --mount=type=cache,target=/root/.bun/install/cache bun install --frozen-lockfile --filter web
COPY apps/web apps/web
WORKDIR /src/apps/web
RUN VITE_TRACKER_ORIGIN="$TRACKER_ORIGIN" SITE_URL="$SITE_URL" bun run build

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src/apps/server
COPY apps/server/go.mod apps/server/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY apps/server ./
COPY --from=web /src/apps/web/dist ./internal/web/static/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/analytics ./cmd/analytics

# The public demo's database: a year back and a year ahead of the build, frozen. Seeded by this
# commit's own code, so the file always matches the server it ships with. SEEDED_AT has to change
# on every build (make passes the time), or a cached file from an earlier build would carry old
# dates into a new release. It runs natively, like the build above; on an amd64 host this is the
# very binary the image ships, from the build cache.
FROM build AS demo-data
ARG VERSION=dev
ARG SEEDED_AT=""
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    test -n "$SEEDED_AT" || { echo "set --build-arg SEEDED_AT, e.g. \$(date -u +%Y-%m-%dT%H:%M:%SZ)" >&2; exit 1; } && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /tmp/analytics ./cmd/analytics && \
    mkdir /demo && \
    echo "seeding the demo as of $SEEDED_AT" && \
    DATABASE_PATH=/demo/demo.db TZ=Europe/Oslo /tmp/analytics seed -public

FROM litestream/litestream:0.5.19@sha256:d079dc4d93507f3ac8c7b6a34ede85433056002eacc463f401dc5624e7fff25c AS litestream

FROM --platform=$BUILDPLATFORM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS assets
SHELL ["/bin/ash", "-o", "pipefail", "-c"]
# DB-IP Lite Country (CC BY 4.0, https://db-ip.com), published monthly as YYYY-MM. Empty = this
# month, falling back to last month early in the month. Set it for a reproducible release build.
ARG DBIP_MONTH=""
RUN apk add --no-cache curl
RUN mkdir -p /geoip && \
    if [ -n "$DBIP_MONTH" ]; then months="$DBIP_MONTH"; \
    else months="$(date +%Y-%m) $(date -d "@$(( $(date +%s) - 2678400 ))" +%Y-%m)"; fi && \
    for m in $months; do \
      curl -fsSL "https://download.db-ip.com/free/dbip-country-lite-${m}.mmdb.gz" | gunzip > /geoip/dbip-country-lite.mmdb && \
      echo "dbip-country-lite-${m}" > /geoip/VERSION && break; \
    done && \
    test -s /geoip/dbip-country-lite.mmdb && \
    sha256sum /geoip/dbip-country-lite.mmdb && cat /geoip/VERSION

FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf AS server
ARG VERSION=dev
LABEL org.opencontainers.image.title="analytics-mlz-no" \
      org.opencontainers.image.description="Lightweight, privacy-friendly, self-hostable web analytics" \
      org.opencontainers.image.source="https://github.com/martinzachariassen/analytics-mlz-no" \
      org.opencontainers.image.documentation="https://github.com/martinzachariassen/analytics-mlz-no#readme" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}"
# Time zones are compiled into the binary (time/tzdata), so only certificates and curl (for
# the health check and the backup upload) are needed. The upgrade picks up security fixes
# Alpine has published since the pinned base image was built.
RUN apk upgrade --no-cache && \
    apk add --no-cache ca-certificates curl && \
    addgroup -g 10001 analytics && \
    adduser -D -H -u 10001 -G analytics analytics && \
    mkdir -p /data && chown analytics:analytics /data
COPY --from=build /out/analytics /usr/local/bin/analytics
COPY --from=litestream /usr/local/bin/litestream /usr/local/bin/litestream
COPY --from=assets /geoip/dbip-country-lite.mmdb /usr/share/geoip/dbip-country-lite.mmdb
COPY --from=assets /geoip/VERSION /usr/share/geoip/VERSION
COPY deploy/docker/litestream.yml /etc/litestream.yml
COPY deploy/docker/entrypoint.sh /usr/local/bin/entrypoint.sh
COPY deploy/docker/backup.sh /usr/local/bin/backup.sh

ENV DATABASE_PATH=/data/analytics.db \
    GEOIP_DB_PATH=/usr/share/geoip/dbip-country-lite.mmdb \
    PORT=8080

USER 10001:10001
VOLUME /data
EXPOSE 8080
# The server listens on ADDR when it is set (as config.go does), otherwise on PORT.
HEALTHCHECK --interval=30s --timeout=3s --start-period=20s --retries=3 \
  CMD port="${ADDR##*:}"; curl -fsS "http://127.0.0.1:${port:-$PORT}/healthz" || exit 1
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]

# The public demo (deploy/gcp: demo.analytics.mlz.no). The file is owned by root and never written: the
# server opens it immutable, and refuses it if its migrations differ from the binary's.
FROM server AS demo
ARG SEEDED_AT=""
LABEL org.opencontainers.image.title="analytics-mlz-no demo" \
      org.opencontainers.image.created="${SEEDED_AT}"
COPY --from=demo-data /demo/demo.db /usr/share/analytics/demo.db
ENV DEMO=1 \
    DATABASE_PATH=/usr/share/analytics/demo.db

# The default target, last: the server image.
FROM server
