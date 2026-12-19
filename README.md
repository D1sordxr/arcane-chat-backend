# Arcane Chat — Backend

English · [Русский](README.ru.md)

> Real-time chat backend in Go: a gRPC API with an HTTP gateway generated from one contract, a stateless WebSocket tier that writes through the API, a Transactional Outbox relayed to Redis Streams, and fan-out delivery to every WebSocket replica.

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
    API -- "presigned PUT" --> S3[(MinIO)]

    PG -- outbox --> OP[outbox-processor]
    OP -- XADD --> RS[(Redis Stream)]
    RS -- "every replica reads<br/>every entry" --> WS
```

1. A client sends a message over its WebSocket (`GET /ws`). `ws-server` holds no business logic: it calls `api` over gRPC using the same `SendMessage` RPC exposed by the HTTP gateway.
2. `api` validates the request, checks membership, and writes the message together with an outbox row in one PostgreSQL transaction. There is no dual write: the message is stored if and only if its event is.
3. `outbox-processor` polls the outbox table in batches (default `100` rows, `200ms` interval) and relays rows to the `chat:events` Redis Stream (`MAXLEN ~ 10000`) via pipelined `XADD` and batched `UPDATE`.
4. Every `ws-server` replica reads the whole stream and pushes each message to its locally connected members. A message that arrived at replica A reaches a client on replica B, so the Gateway needs no sticky sessions.

The API contract lives in [arcane-chat-contracts](https://github.com/D1sordxr/arcane-chat-contracts) (`v0.2.0`): `.proto` files with `google.api.http` annotations and `protovalidate` rules, generating both the gRPC server and the `grpc-gateway` HTTP surface (and an OpenAPI v2 spec; [arcane-chat-frontend](https://github.com/D1sordxr/arcane-chat-frontend) currently uses hand-written TypeScript types).

## Design decisions

- **One contract, two transports.** `api` serves gRPC; the gateway is a separate HTTP server that dials it. Browsers use REST with an `HttpOnly`, `SameSite=Lax` cookie (`jwt`, `AUTH_COOKIE_SECURE` in production), which the gateway turns into `authorization` metadata; `Login` and `Logout` set and clear the cookie.
- **Identity comes only from the token.** No write request carries a `user_id`.
- **Idempotent sends.** Both `SendMessage` and `SendVoiceMessage` require a client-generated UUID `idempotency_key` backed by a partial unique index `(user_id, idempotency_key)`, so retries cannot create duplicates.
- **Voice without proxying bytes.** `CreateVoiceUpload` returns a presigned `PUT` URL (15-minute TTL, bucket `voices`) and an object key; the browser uploads to MinIO directly and `SendVoiceMessage` passes the key.
- **Fan-out, not load balancing.** The Redis Stream is read by every `ws-server` replica rather than shared through one consumer group that would split messages across replicas.
- **Cursor pagination** by `int64` cursor; no offsets.
- **Errors as gRPC statuses.** Domain errors map to codes in one interceptor; validation failures carry `BadRequest` field violations rendered as JSON by the gateway.
- **Request correlation.** The gateway accepts or generates `X-Request-Id`, propagates it to gRPC metadata, and returns it so HTTP and gRPC logs share one ID.
- **Shared infrastructure package.** Logging, app runner, PostgreSQL, Redis, and HTTP server helpers are imported from [D1sordxr/packages](https://github.com/D1sordxr/packages) (`v0.4.0`).

## Services

| Binary | Responsibility | Health / ports |
|---|---|---|
| [cmd/api](cmd/api) | gRPC server and `grpc-gateway` HTTP server | HTTP `HTTP_PORT` (`:8080`, `GET /healthz`), gRPC `GRPC_PORT` (`:9090`) |
| [cmd/ws-server](cmd/ws-server) | WebSocket connections: client registry, gRPC send, stream fan-out | HTTP `HTTP_PORT` (`:8081`, `GET /ws`, `GET /healthz`) |
| [cmd/outbox-processor](cmd/outbox-processor) | Transactional outbox relay to Redis Streams | background worker (no HTTP/gRPC server yet) |
| [cmd/migrate](cmd/migrate) | `goose` SQL migrations, run as a Kubernetes Job before workloads | one-shot CLI |

## Status

| Part | State |
|---|---|
| `api`: gRPC services, HTTP gateway, cookie auth, `protovalidate`, error mapping, `X-Request-Id`, `/healthz` | done |
| Schema & migrations (`20260908170300_rewrite_schema`, `20261217043000_add_message_idempotency_key`) | done |
| `ws-server`: `net/http` WebSocket tier, Origin & cookie checks, gRPC client to `api`, Redis Streams fan-out | done |
| `outbox-processor`: drain loop, batched `UPDATE`, pipelined `XADD` | done (`LISTEN/NOTIFY` wake-up and processed-row cleanup next) |
| Shared infrastructure via [D1sordxr/packages](https://github.com/D1sordxr/packages) (`v0.4.0`) | done (`app`, `log`, `postgres`, `redis`, `httpserver`) |
| Container packaging (`FROM scratch`, uid `65532`) and private `ghcr.io` publishing | done ([images.yml](.github/workflows/images.yml)) |
| Voice messages (separate public MinIO endpoint for presigned `PUT` over `:8443`) | next stage (`CreateVoiceUpload` / `SendVoiceMessage` RPCs exist; currently signs against `MINIO_ENDPOINT`) |

## Running

There is no `docker-compose`. In Kubernetes, the cluster comes from [arcane-cluster](https://github.com/D1sordxr/arcane-cluster) and PostgreSQL, Redis, MinIO, and Vault-backed secrets are deployed by [arcane-chat-deploy](https://github.com/D1sordxr/arcane-chat-deploy).

```bash
make run               # api with local.env: HTTP gateway :8080, gRPC :9090
make run-ws-server     # ws-server on :8081
make images            # build local arcane-chat/<service>:<IMAGE_TAG> images (default dev)
make check             # build-go, vet, test (-race -shuffle=on), lint (golangci-lint)
make test-integration  # Postgres + Redis testcontainers + full E2E flow
make install-tools     # install gowrap, mockgen, ifacemaker into ./bin
make generate          # regenerate mocks, interfaces, and tracing wrappers
```

Configuration is read strictly from environment variables. For local runs, copy the template (`cp local.env.example local.env`, gitignored); `make run` and `make run-ws-server` source `local.env` (dummy dev defaults). In the cluster, the same variables come from `ConfigMap`s and Kubernetes `Secret`s synced from Vault by External Secrets Operator.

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
| `POST` | `/v1/auth/register` | `UserService.Register` |
| `POST` | `/v1/auth/login` | `UserService.Login` — sets the auth cookie |
| `POST` | `/v1/auth/logout` | `UserService.Logout` — clears the auth cookie |
| `GET` | `/v1/auth/me` | `UserService.GetCurrentUser` |
| `GET` | `/v1/users` | `UserService.ListUsers` |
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
  application/         # use cases: user, chat, message, outbox
  infrastructure/      # apiclient, audio, config, jwt, minio, postgres, redis, ws
  pkg/validate/        # protovalidate helpers
  transport/
    grpc/              # handlers, interceptors, error mapping
    gateway/           # grpc-gateway HTTP server: cookie auth, CORS, request logging, /healthz
    ws/                # net/http WebSocket server: cookie auth, Origin check, gRPC send, fan-out, /healthz
migrations/            # embedded goose SQL migrations
pkg/gowrap/            # tracing wrapper template
tests/integration/     # PostgreSQL, Redis Stream, and E2E integration tests (testcontainers)
```

## Tech

Go 1.27 · gRPC · grpc-gateway v2 · protovalidate · gorilla/websocket · pgx v5 · go-redis v9 · MinIO Go v7 · goose v3 · log/slog · testcontainers-go · [arcane-chat-contracts](https://github.com/D1sordxr/arcane-chat-contracts) · [D1sordxr/packages](https://github.com/D1sordxr/packages)

## License

MIT, see [LICENSE](LICENSE).
