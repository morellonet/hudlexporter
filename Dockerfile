# syntax=docker/dockerfile:1.7

# Stage 1: Build static Go binaries (CLI + thin Web wrapper)
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath \
      -ldflags="-s -w -X github.com/morellonet/hudlexporter/internal/cli.Version=${VERSION}" \
      -o /out/hudlexporter ./cmd/hudlexporter && \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath \
      -ldflags="-s -w -X github.com/morellonet/hudlexporter/internal/cli.Version=${VERSION}" \
      -o /out/hudlexporter-web ./cmd/hudlexporter-web

# Stage 2: Minimalistic, hardened Alpine Linux runtime
FROM alpine:3.21

LABEL org.opencontainers.image.title="hudlexporter" \
      org.opencontainers.image.description="Minimalistic self-hosted web UI wrapping the hudlexporter CLI" \
      org.opencontainers.image.source="https://github.com/morellonet/hudlexporter" \
      org.opencontainers.image.licenses="MIT"

# Pull latest Alpine security patches and install only required runtime packages
RUN apk --no-cache upgrade && \
    apk add --no-cache \
      ca-certificates \
      chromium \
      ffmpeg \
      font-noto \
      tini \
      tzdata && \
    addgroup -g 1000 -S hudl && \
    adduser -u 1000 -S -G hudl -h /tmp/hudl-home -s /sbin/nologin hudl && \
    mkdir -p /data /tmp/hudlexporter /tmp/hudl-home && \
    chown 1000:1000 /data /tmp/hudlexporter /tmp/hudl-home && \
    chmod 0700 /data /tmp/hudlexporter /tmp/hudl-home

# Install read-only, root-owned binaries so the non-root runtime process cannot modify them
COPY --from=builder --chmod=0555 /out/hudlexporter /usr/local/bin/hudlexporter
COPY --from=builder --chmod=0555 /out/hudlexporter-web /usr/local/bin/hudlexporter-web

ENV HUDLEXPORTER_BIN=/usr/local/bin/hudlexporter \
    HUDLEXPORTER_BROWSER=/usr/bin/chromium-browser \
    HUDLEXPORTER_NO_SANDBOX=1 \
    HUDLEXPORTER_DATA_DIR=/data \
    HUDLEXPORTER_TMP_DIR=/tmp/hudlexporter \
    HUDLEXPORTER_LISTEN=:8080 \
    HOME=/tmp/hudl-home \
    XDG_CACHE_HOME=/tmp/hudl-home/.cache \
    XDG_CONFIG_HOME=/tmp/hudl-home/.config

USER 1000:1000
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1

ENTRYPOINT ["/sbin/tini", "--", "/usr/local/bin/hudlexporter-web"]
