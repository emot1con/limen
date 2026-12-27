# syntax=docker/dockerfile:1.7

FROM golang:1.27-alpine AS builder

WORKDIR /src

RUN apk add --no-cache ca-certificates tzdata

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

FROM alpine:3.21 AS runtime

RUN apk upgrade --no-cache \
    && apk add --no-cache ca-certificates tzdata \
    && addgroup -S app \
    && adduser -S -G app -h /app app

WORKDIR /app
COPY --from=builder /out/api /app/api

USER app
EXPOSE 8080

# /health always answers 200; the body says whether Postgres and Redis are reachable.
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
    CMD out="$(wget -q -T 3 -O- "http://127.0.0.1:${APP_PORT:-8000}/health")" \
        && echo "$out" | grep -q '"postgres":"ok"' \
        && echo "$out" | grep -q '"redis":"ok"' || exit 1

ENTRYPOINT ["/app/api"]
