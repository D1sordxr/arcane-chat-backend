# Arcane Chat — Backend

English · [Русский](README.ru.md)

> Real-time chat backend in Go: a gRPC API with an HTTP gateway generated from one contract, a stateless WebSocket tier that writes through the API, a Transactional Outbox driven by PostgreSQL `LISTEN/NOTIFY` and relayed to Redis Streams, and fan-out delivery to every WebSocket replica.

![Go](https://img.shields.io/badge/Go%201.27-00ADD8?style=flat-square&logo=go&logoColor=white)
![gRPC](https://img.shields.io/badge/gRPC%20+%20Gateway-244c5a?style=flat-square&logo=grpc&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-4169E1?style=flat-square&logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis%20Streams-DC382D?style=flat-square&logo=redis&logoColor=white)
![MinIO](https://img.shields.io/badge/MinIO-C72E49?style=flat-square&logo=minio&logoColor=white)
![Docker](https://img.shields.io/badge/scratch%20%7C%20GHCR-2496ED?style=flat-square&logo=docker&logoColor=white)

Part of the **Arcane Chat** ecosystem: [Cluster](https://github.com/D1sordxr/arcane-cluster) · [Contracts](https://github.com/D1sordxr/arcane-chat-contracts) · **Backend** · [Frontend](https://github.com/D1sordxr/arcane-chat-frontend) · [Deploy](https://github.com/D1sordxr/arcane-chat-deploy)

## Architecture

```mermaid
flowchart LR
    B[Browser] -- "REST + cookie" --> GW["api: HTTP gateway"]
    B <-- WebSocket --> WS["ws-server × N"]

    GW -- gRPC --> API["api: gRPC"]
    WS -- "gRPC SendMessage" --> API

    API -- "message + outbox row<br/>one transaction" --> PG[(PostgreSQL)]
    API -- "offline SigV4<br/>presigned PUT" --> S3[(MinIO)]

    PG -- "outbox +<br/>LISTEN/NOTIFY" --> OP[outbox-processor]
    OP -- XADD --> RS[(Redis Stream)]
    RS -- "every replica reads<br/>every entry" --> WS
```

1. A client sends a message over its WebSocket (`GET /ws`). `ws-server` holds no business logic: it calls `api` over gRPC using the same `SendMessage` RPC exposed by the HTTP gateway.
2. `api` validates the request, checks membership, and writes the message together with an outbox row in one PostgreSQL transaction. `OutboxStore.Save` executes `INSERT ... SELECT pg_notify('outbox_events', '')` in a single CTE so the notification is delivered strictly on `COMMIT`. There is no dual write: the message is stored if and only if its event is.
3. `outbox-processor` wakes immediately via `OutboxListener` (`LISTEN outbox_events` with auto-reconnect) backed by a fallback poll ticker (`OUTBOX_POLL_INTERVAL`, default `200ms`, `10s` in cluster). It drains pending rows in batches (`OUTBOX_BATCH_SIZE`, default `100`) into the `chat:events` Redis Stream (`MAXLEN ~ 10000`) via pipelined `XADD` and batched `UPDATE`. A separate `outbox.Cleaner` periodically purges `processed` rows older than `OUTBOX_CLEANUP_RETENTION` (`24h`) in batches (`1000`) using the partial index `idx_outbox_processed_updated_at`.
4. Every `ws-server` replica reads the whole stream and pushes each message to its locally connected members. A message that arrived at replica A reaches a client on replica B, so the Gateway needs no sticky sessions.

The API contract lives in [arcane-chat-contracts](https://github.com/D1sordxr/arcane-chat-contracts) (`v0.3.0`): `.proto` files with `google.api.http` annotations and `protovalidate` rules, generating both the gRPC server and the `grpc-gateway` HTTP surface (and an OpenAPI v2 spec; [arcane-chat-frontend](https://github.com/D1sordxr/arcane-chat-frontend) currently uses hand-written TypeScript types).

## Design decisions

- **One contract, two transports.** `api` serves gRPC; the gateway is a separate HTTP server that dials it. Browsers use REST with an `HttpOnly`, `SameSite=Lax` cookie (`jwt`, `AUTH_COOKIE_SECURE` in production), which the gateway turns into `authorization` metadata; `Login` and `Logout` set and clear the cookie. `AUTH_COOKIE_TTL` controls both the cookie and the JWT, so they expire together. When the JWT expires, `ws-server` sends an `unauthorized` frame and closes the open socket.
- **Auth rate limiting.** An in-memory per-IP token bucket protects `POST /v1/auth/login` and `POST /v1/auth/register` (`AUTH_RATE_LIMIT_REQUESTS=10`, `AUTH_RATE_LIMIT_WINDOW=1m`, `AUTH_RATE_LIMIT_TRUST_PROXY=false`, capped at `10000` client entries). Excess requests get `429 Too Many Requests` with `Retry-After` while preserving CORS and `X-Request-Id`.
- **Identity comes only from the token.** No write request carries a `user_id`.
- **Idempotent sends.** Both `SendMessage` and `SendVoiceMessage` require a client-generated UUID `idempotency_key` backed by a partial unique index `(user_id, idempotency_key)`, so retries cannot create duplicates.
- **Voice without proxying bytes.** `api` keeps two MinIO clients: an internal `Connection` (`MINIO_ENDPOINT`) for health checks (`ListBuckets`: a failure at startup stops the process, later failures of the 30s check are only logged, so text messaging survives a MinIO restart) and an offline `NewSigner` (`MINIO_PUBLIC_ENDPOINT`, `MINIO_PUBLIC_USE_SSL`, explicit `MINIO_REGION`, default `us-east-1`) that computes SigV4 presigned `PUT` URLs (15-minute TTL, bucket `voices`) locally without querying the public host over DNS. The URL signs the `Content-Type` and `Content-Length` validated by `CreateVoiceUpload` (`audio/webm`, `audio/ogg`, `audio/wav` or `audio/mpeg`, up to 10 MiB), so MinIO answers `403` to a `PUT` with any other type or size; the client sends the declared type verbatim, without a `;codecs=` suffix. The browser uploads directly to MinIO and `SendVoiceMessage` passes the object key, which must be a `<chat_id>/<uuid>` key of the same chat.
- **Fan-out, not load balancing.** The Redis Stream is read by every `ws-server` replica rather than shared through one consumer group that would split messages across replicas.
- **Cursor pagination**, no offsets: messages by `int64` id, user search by an opaque string cursor over `(lower(username), id)`. The chat list is returned whole.
- **User search instead of a user list.** `GET /v1/users?query=` matches a part of the username or a full email, both case-insensitive, and never returns email. Usernames are not unique, so searching by the full email is the way to tell namesakes apart.
- **Errors as gRPC statuses.** Domain errors map to codes in one interceptor; validation failures carry `BadRequest` field violations rendered as JSON by the gateway.
- **Request correlation.** The gateway accepts or generates `X-Request-Id`, propagates it to gRPC metadata, and returns it so HTTP and gRPC logs share one ID.
- **Shared infrastructure package.** Logging, app runner, PostgreSQL, Redis, and HTTP server helpers are imported from [D1sordxr/packages](https://github.com/D1sordxr/packages) (`v1.0.0`).

## Services

| Binary | Responsibility | Health / ports |
|---|---|---|
| [cmd/api](cmd/api) | gRPC server, `grpc-gateway` HTTP server, auth rate limiter, offline MinIO presigner | HTTP `HTTP_PORT` (`:8080`, `GET /healthz`), gRPC `GRPC_PORT` (`:9090`) |
| [cmd/ws-server](cmd/ws-server) | WebSocket connections: client registry, gRPC send, stream fan-out | HTTP `HTTP_PORT` (`:8081`, `GET /ws`, `GET /healthz`) |
| [cmd/outbox-processor](cmd/outbox-processor) | Transactional outbox relay (`LISTEN/NOTIFY` + fallback polling) and batched `processed` cleanup | background worker (no HTTP/gRPC server yet) |
| [cmd/migrate](cmd/migrate) | `goose` SQL migrations, run as a Kubernetes Job before workloads | one-shot CLI |

## Status

| Part | State |
|---|---|
| `api`: gRPC services, HTTP gateway, cookie auth, per-IP auth rate limiting, `protovalidate`, error mapping, `X-Request-Id`, `/healthz` | done |
| Schema & migrations (`20260908170300_rewrite_schema`, `20261217043000_add_message_idempotency_key`, `20261219140000_add_outbox_processed_cleanup_index`) | done |
| `ws-server`: `net/http` WebSocket tier, Origin & cookie checks, gRPC client to `api`, Redis Streams fan-out | done |
| `outbox-processor`: `LISTEN/NOTIFY` wake-up with auto-reconnect, fallback ticker, drain loop, pipelined `XADD`, batched `UPDATE`, batched `processed` cleanup (`outbox.Cleaner`) | done |
| Voice messages: split internal MinIO client + offline SigV4 presigner (`MINIO_PUBLIC_*`, `MINIO_REGION`) | done (deployed & verified over MinIO `:8443` via [arcane-chat-deploy](https://github.com/D1sordxr/arcane-chat-deploy)) |
| Shared infrastructure via [D1sordxr/packages](https://github.com/D1sordxr/packages) (`v1.0.0`) | done (`app`, `log`, `postgres`, `redis`, `httpserver`) |
| Container packaging (`FROM scratch`, uid `65532`) and private `ghcr.io` publishing | done ([images.yml](.github/workflows/images.yml)) |

## Configuration

Configuration is read strictly from environment variables. For local runs, copy the template (`cp local.env.example local.env`, gitignored); the `make run*` targets source `local.env` (dummy dev defaults). In the cluster, the same variables come from `ConfigMap`s and Kubernetes `Secret`s synced from Vault by External Secrets Operator.

Key feature variables (beyond core `APP_ENV`, `HTTP_PORT`, `GRPC_PORT`, `HTTP_ALLOWED_ORIGINS`, `POSTGRES_*`, `REDIS_*`, `JWT_SECRET_KEY`, `AUTH_COOKIE_*`, `LOG_*`):

| Variable | Default | Component | Description |
|---|---|---|---|
| `MINIO_ENDPOINT` | *(required)* | `api` | Internal MinIO S3 endpoint used for 30s `ListBuckets` health checks |
| `MINIO_USE_SSL` | `false` | `api` | Use TLS for the internal MinIO connection |
| `MINIO_PUBLIC_ENDPOINT` | `MINIO_ENDPOINT` | `api` | Public host/port embedded into offline presigned `PUT` URLs (e.g. `<host>:8443`) |
| `MINIO_PUBLIC_USE_SSL` | `MINIO_USE_SSL` | `api` | Use HTTPS for presigned `PUT` URLs (`true` behind TLS Gateway) |
| `MINIO_REGION` | `us-east-1` | `api` | Explicit region enabling offline SigV4 signing without bucket-location lookup |
| `AUTH_COOKIE_TTL` | `48h` | `api` | Lifetime of the auth cookie and the JWT inside it |
| `AUTH_RATE_LIMIT_REQUESTS` | `10` | `api` | Token bucket capacity per IP on `POST /v1/auth/login` and `/v1/auth/register` (`0` disables) |
| `AUTH_RATE_LIMIT_WINDOW` | `1m` | `api` | Refill window for the auth token bucket |
| `AUTH_RATE_LIMIT_TRUST_PROXY` | `false` | `api` | Trust `X-Forwarded-For` / `X-Real-IP` when running behind Gateway / reverse proxy |
| `OUTBOX_BATCH_SIZE` | `100` | `outbox-processor` | Pending outbox rows claimed per batch (`FOR UPDATE SKIP LOCKED`) |
| `OUTBOX_POLL_INTERVAL` | `200ms` | `outbox-processor` | Fallback poll interval alongside `LISTEN/NOTIFY` (`10s` in cluster) |
| `OUTBOX_BATCH_TIMEOUT` | `10s` | `outbox-processor` | Timeout per relay or cleanup batch |
| `OUTBOX_CLEANUP_RETENTION` | `24h` | `outbox-processor` | Retention age for `processed` outbox rows (`0` disables `outbox.Cleaner`) |
| `OUTBOX_CLEANUP_INTERVAL` | `1h` | `outbox-processor` | Sweep interval for deleting expired `processed` outbox rows |
| `OUTBOX_CLEANUP_BATCH_SIZE` | `1000` | `outbox-processor` | Max `processed` rows deleted per SQL statement |

## Running & testing

There is no `docker-compose`. In Kubernetes, the cluster comes from [arcane-cluster](https://github.com/D1sordxr/arcane-cluster) and PostgreSQL, Redis, MinIO, and Vault-backed secrets are deployed by [arcane-chat-deploy](https://github.com/D1sordxr/arcane-chat-deploy).

```bash
cp local.env.example local.env
make run-migrate       # apply SQL migrations with local.env
make run               # api with local.env: HTTP gateway :8080, gRPC :9090
make run-ws-server     # ws-server on :8081
make run-outbox-processor  # outbox relay to Redis Streams
make images            # build local arcane-chat/<service>:<IMAGE_TAG> images (default dev)
make check             # build-go, vet, test (-race -shuffle=on), lint (golangci-lint)
make test-integration  # Postgres + Redis + MinIO testcontainers + outbox LISTEN/cleanup + full E2E flow
make install-tools     # install gowrap, mockgen, ifacemaker into ./bin
make generate          # regenerate mocks, interfaces, and tracing wrappers
```

SQL migrations live in [migrations](migrations) (5 embedded `goose` files, latest `20261219140000_add_outbox_processed_cleanup_index.sql` adding `idx_outbox_processed_updated_at`). Integration tests in [tests/integration](tests/integration) spin up PostgreSQL, Redis, and MinIO (the image digest pinned in `arcane-chat-deploy`) via `testcontainers-go` and cover store constraints, idempotency, cursor pagination, user search (`user_search_test.go`), commit-only `LISTEN/NOTIFY` and batched cleanup (`outbox_features_test.go`), rejection of voice uploads with a wrong type or size (`voice_upload_test.go`), Redis Streams fan-out, and a two-replica WebSocket E2E flow.

## Containers & CI

- **[Dockerfile](Dockerfile):** multi-stage build (`golang:1.27-alpine` → `scratch`, `CGO_ENABLED=0`, `USER 65532:65532`) shared across all four binaries via `--build-arg SERVICE=<name>`. Debug in Kubernetes with `kubectl debug` rather than a shell.
- **[images.yml](.github/workflows/images.yml):** runs on pushes to `main` (ignoring `*.md`-only changes), `v*` tags, and manual dispatch. Builds and pushes `linux/amd64` images to private `ghcr.io` with tags `sha-<7>`, `<semver>`, and `latest` (on `main`):
  - `ghcr.io/d1sordxr/arcane-chat-api`
  - `ghcr.io/d1sordxr/arcane-chat-ws-server`
  - `ghcr.io/d1sordxr/arcane-chat-outbox-processor`
  - `ghcr.io/d1sordxr/arcane-chat-migrate`
- **[ci.yml](.github/workflows/ci.yml):** runs `Build & Test` (`go mod tidy` check, `build`, `vet`, `-race -shuffle=on` tests with coverage), `Lint` (`gofmt`, `golangci-lint v2.16.0`), and `Integration` (`-tags=integration` with testcontainers).

## REST surface

| Method | Path | RPC |
|---|---|---|
| `POST` | `/v1/auth/register` | `UserService.Register` (rate-limited) |
| `POST` | `/v1/auth/login` | `UserService.Login` — sets the auth cookie (rate-limited) |
| `POST` | `/v1/auth/logout` | `UserService.Logout` — clears the auth cookie |
| `GET` | `/v1/auth/me` | `UserService.GetCurrentUser` |
| `GET` | `/v1/users` | `UserService.SearchUsers` — `query` (2–254 characters), `limit` (default 20, max 100), `cursor` |
| `POST` | `/v1/chats` | `ChatService.CreateChat` |
| `GET` | `/v1/chats` | `ChatService.ListChatPreviews` |
| `POST` | `/v1/chats/{chat_id}/members` | `ChatService.AddMember` |
| `POST` | `/v1/chats/{chat_id}/messages` | `MessageService.SendMessage` |
| `GET` | `/v1/chats/{chat_id}/messages` | `MessageService.ListMessages` |
| `POST` | `/v1/chats/{chat_id}/voice-uploads` | `MessageService.CreateVoiceUpload` |
| `POST` | `/v1/chats/{chat_id}/voice-messages` | `MessageService.SendVoiceMessage` |

`UserService.ListUserChatIds` has no HTTP mapping: it is an internal gRPC call from `ws-server`.

## Project layout

```text
.github/workflows/     # ci.yml (build/lint/integration) and images.yml (GHCR)
cmd/                   # composition roots: api, ws-server, outbox-processor, migrate
internal/
  domain/              # entities, value objects, domain errors (user, chat, message, outbox)
  application/         # use cases: user, chat, message, outbox (processor, relay, cleaner)
  infrastructure/      # apiclient, audio, config, jwt, minio (conn + signer), postgres (incl. listener), redis, ws
  pkg/validate/        # protovalidate helpers
  transport/
    grpc/              # handlers, interceptors, error mapping
    gateway/           # grpc-gateway HTTP server: cookie auth, auth rate limiting, CORS, request logging, /healthz
    ws/                # net/http WebSocket server: cookie auth, Origin check, gRPC send, fan-out, /healthz
migrations/            # 5 embedded goose SQL migrations (latest: 20261219140000)
pkg/gowrap/            # tracing wrapper template
tests/integration/     # PostgreSQL, outbox LISTEN/cleanup, Redis Stream, and 2-replica E2E tests (testcontainers)
```

## Tech

Go 1.27 · gRPC · grpc-gateway v2 · protovalidate · gorilla/websocket · pgx v5 · go-redis v9 · MinIO Go v7 · goose v3 · log/slog · testcontainers-go · [arcane-chat-contracts](https://github.com/D1sordxr/arcane-chat-contracts) · [D1sordxr/packages](https://github.com/D1sordxr/packages)

## License

MIT, see [LICENSE](LICENSE).
