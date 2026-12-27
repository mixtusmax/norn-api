# Stage 1: Build React + Vite Frontend
FROM node:20-alpine AS web-builder
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml* ./
RUN pnpm install --frozen-lockfile || pnpm install
COPY web/ ./
RUN pnpm build

# Stage 2: Build Clean-Room Go Static Binary
FROM golang:1.22-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/norn-api ./cmd/norn-api

# Stage 3: Minimal Runtime Image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=go-builder /out/norn-api /app/norn-api
COPY --from=web-builder /src/web/dist /app/web/dist
ENV NORN_ADDR=:3080
ENV NORN_WEB_DIR=/app/web/dist
ENV NORN_DATA_FILE=/data/norn.db
EXPOSE 3080
ENTRYPOINT ["/app/norn-api"]
