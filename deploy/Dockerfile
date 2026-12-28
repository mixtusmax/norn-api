# Stage 1: Build React + Vite Frontend (Norn Design System v5.0)
FROM node:20-alpine AS web-builder
WORKDIR /src/web
RUN corepack enable && corepack prepare pnpm@10.33.0 --activate
COPY web/package.json web/pnpm-lock.yaml* ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# Stage 2: Build Clean-Room Go Static Binary (Zero-CGO)
FROM golang:1.22-alpine AS go-builder
ARG VERSION=1.0.0
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w -X github.com/mixtusmax/norn-api/internal/version.Version=${VERSION} -X github.com/mixtusmax/norn-api/internal/version.Commit=${COMMIT} -X github.com/mixtusmax/norn-api/internal/version.BuildDate=${BUILD_DATE}" \
    -o /out/norn-api ./cmd/norn-api

# Stage 3: Hardened Minimal Non-Root Runtime Image
FROM alpine:3.20
ARG VERSION=1.0.0
ARG COMMIT=unknown
LABEL org.opencontainers.image.title="Norn API" \
      org.opencontainers.image.description="Clean-room multi-protocol AI API gateway and asset management platform" \
      org.opencontainers.image.source="https://github.com/mixtusmax/norn-api" \
      org.opencontainers.image.licenses="AGPL-3.0-or-later" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}"

RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 10001 -S norn && \
    adduser -u 10001 -S -G norn -H norn && \
    mkdir -p /app /data && \
    chown -R norn:norn /app /data

WORKDIR /app
COPY --from=go-builder --chown=norn:norn /out/norn-api /app/norn-api
COPY --from=web-builder --chown=norn:norn /src/web/dist /app/web/dist
COPY --chown=norn:norn LICENSE NOTICE /app/

USER norn:norn

ENV NORN_ADDR=:3080 \
    NORN_WEB_DIR=/app/web/dist \
    NORN_DATA_FILE=/data/norn.db

EXPOSE 3080
VOLUME ["/data"]

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:3080/healthz >/dev/null || exit 1

ENTRYPOINT ["/app/norn-api"]
