# Arcane Chat — Backend

[English](README.md) · Русский

> Real-time бэкенд **Arcane Chat** на Go: gRPC API с HTTP-шлюзом из единого контракта, stateless-слой WebSocket с записью через API, Transactional Outbox с пробуждением через PostgreSQL `LISTEN/NOTIFY` и ретрансляцией в Redis Streams, и fan-out доставка в каждую реплику WebSocket.

![Go](https://img.shields.io/badge/Go%201.27-00ADD8?style=flat-square&logo=go&logoColor=white)
![gRPC](https://img.shields.io/badge/gRPC%20+%20Gateway-244c5a?style=flat-square&logo=grpc&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-4169E1?style=flat-square&logo=postgresql&logoColor=white)
![Redis](https://img.shields.io/badge/Redis%20Streams-DC382D?style=flat-square&logo=redis&logoColor=white)
![MinIO](https://img.shields.io/badge/MinIO-C72E49?style=flat-square&logo=minio&logoColor=white)
![Docker](https://img.shields.io/badge/scratch%20%7C%20GHCR-2496ED?style=flat-square&logo=docker&logoColor=white)

Часть экосистемы **Arcane Chat**: [Cluster](https://github.com/D1sordxr/arcane-cluster) · [Contracts](https://github.com/D1sordxr/arcane-chat-contracts) · **Backend** · [Frontend](https://github.com/D1sordxr/arcane-chat-frontend) · [Deploy](https://github.com/D1sordxr/arcane-chat-deploy)

## Архитектура

```mermaid
flowchart LR
    B[Браузер] -- "REST + cookie" --> GW["api: HTTP gateway"]
    B <-- WebSocket --> WS["ws-server × N"]

    GW -- gRPC --> API["api: gRPC"]
    WS -- "gRPC SendMessage" --> API

    API -- "сообщение + строка outbox<br/>в одной транзакции" --> PG[(PostgreSQL)]
    API -- "офлайн SigV4<br/>presigned PUT" --> S3[(MinIO)]

    PG -- "outbox +<br/>LISTEN/NOTIFY" --> OP[outbox-processor]
    OP -- XADD --> RS[(Redis Stream)]
    RS -- "каждая реплика читает<br/>все записи" --> WS
```

1. Клиент отправляет сообщение по WebSocket (`GET /ws`). `ws-server` не держит бизнес-логику: он вызывает `api` по gRPC — тот же RPC `SendMessage`, что и HTTP-шлюз.
2. `api` валидирует запрос, проверяет участие в чате и записывает сообщение вместе со строкой outbox в одной транзакции PostgreSQL. `OutboxStore.Save` выполняет `INSERT ... SELECT pg_notify('outbox_events', '')` одним CTE-запросом, поэтому уведомление уходит строго после `COMMIT`. Двойной записи нет: сообщение сохраняется тогда и только тогда, когда сохранено его событие.
3. `outbox-processor` просыпается мгновенно через `OutboxListener` (`LISTEN outbox_events` с авто-переподключением), а страховочный тикер (`OUTBOX_POLL_INTERVAL`, по умолчанию `200ms`, в кластере `10s`) гарантирует доставку при сбоях. Записи вычитываются батчами (`OUTBOX_BATCH_SIZE`, по умолчанию `100`) и отправляются в Redis Stream `chat:events` (`MAXLEN ~ 10000`) через pipelined `XADD` и батчевый `UPDATE`. Отдельный компонент `outbox.Cleaner` периодически удаляет `processed`-строки старше `OUTBOX_CLEANUP_RETENTION` (`24h`) порциями по `1000` по частичному индексу `idx_outbox_processed_updated_at`.
4. Каждая реплика `ws-server` читает весь поток и доставляет каждое сообщение подключённым к ней участникам. Сообщение, пришедшее в реплику A, дойдёт до клиента на реплике B — sticky sessions на Gateway не нужны.

Контракт API живёт в [arcane-chat-contracts](https://github.com/D1sordxr/arcane-chat-contracts) (`v0.3.0`): `.proto`-файлы с аннотациями `google.api.http` и правилами `protovalidate`, из которых генерируются gRPC-сервер, REST-слой `grpc-gateway` и OpenAPI v2 (в [arcane-chat-frontend](https://github.com/D1sordxr/arcane-chat-frontend) сейчас используются вручную описанные TypeScript-типы).

## Ключевые решения

- **Один контракт — два транспорта.** `api` обслуживает gRPC, а шлюз — отдельный HTTP-сервер перед ним. Браузеры ходят по REST с `HttpOnly`, `SameSite=Lax` cookie (`jwt`, в проде с `AUTH_COOKIE_SECURE`), которую шлюз преобразует в метаданные `authorization`; `Login` и `Logout` выставляют и очищают cookie. `AUTH_COOKIE_TTL` задаёт срок жизни и cookie, и JWT, поэтому они истекают одновременно. По истечении JWT `ws-server` отправляет кадр `unauthorized` и закрывает открытый сокет.
- **Rate limiting на авторизацию.** In-memory per-IP token bucket защищает `POST /v1/auth/login` и `POST /v1/auth/register` (`AUTH_RATE_LIMIT_REQUESTS=10`, `AUTH_RATE_LIMIT_WINDOW=1m`, `AUTH_RATE_LIMIT_TRUST_PROXY=false`, лимит `10000` записей). При превышении возвращается `429 Too Many Requests` с `Retry-After` и сохранёнными заголовками CORS и `X-Request-Id`.
- **Идентичность только из токена.** Ни один записывающий запрос не передаёт `user_id`.
- **Идемпотентная отправка.** И `SendMessage`, и `SendVoiceMessage` требуют клиентский UUID `idempotency_key`, защищённый частичным уникальным индексом `(user_id, idempotency_key)`, — повторы не создают дубликатов.
- **Голосовые без проксирования байтов.** `api` держит два клиента MinIO: внутренний `Connection` (`MINIO_ENDPOINT`) для health-check (`ListBuckets`: сбой на старте останавливает процесс, сбои последующих проверок раз в 30с только логируются, поэтому текстовые сообщения переживают перезапуск MinIO) и офлайн-подписчик `NewSigner` (`MINIO_PUBLIC_ENDPOINT`, `MINIO_PUBLIC_USE_SSL`, явный `MINIO_REGION`, по умолчанию `us-east-1`), который вычисляет SigV4 presigned `PUT` URL (TTL 15 минут, бакет `voices`) локально без DNS-запросов к публичному хосту. В URL подписаны `Content-Type` и `Content-Length`, проверенные в `CreateVoiceUpload` (`audio/webm`, `audio/ogg`, `audio/wav` или `audio/mpeg`, до 10 МиБ), поэтому на `PUT` с другим типом или размером MinIO отвечает `403`; клиент передаёт заявленный тип дословно, без суффикса `;codecs=`. Браузер загружает файл напрямую в MinIO, а `SendVoiceMessage` передаёт ключ объекта — принимается только ключ вида `<chat_id>/<uuid>` этого же чата.
- **Fan-out вместо балансировки.** Поток Redis читает каждая реплика `ws-server`, а не одна consumer group, которая делила бы сообщения между репликами.
- **Курсорная пагинация** без offset: сообщения по `int64` id, поиск пользователей по непрозрачному строковому курсору над `(lower(username), id)`. Список чатов отдаётся целиком.
- **Поиск пользователей вместо полного списка.** `GET /v1/users?query=` ищет по части имени или по полному email без учёта регистра и никогда не возвращает email. Имена не уникальны, поэтому различить тёзок можно поиском по полному email.
- **Ошибки как gRPC-статусы.** Доменные ошибки маппятся в коды в одном интерсепторе; ошибки валидации возвращают `BadRequest` с нарушениями по полям, которые шлюз сериализует в JSON.
- **Корреляция запросов.** Шлюз принимает или генерирует `X-Request-Id`, пробрасывает его в метаданные gRPC и возвращает в ответе — логи HTTP и gRPC одного запроса связаны общим ID.
- **Общая инфраструктурная библиотека.** Логирование, раннер приложений, хелперы PostgreSQL, Redis и HTTP-сервера вынесены в [D1sordxr/packages](https://github.com/D1sordxr/packages) (`v1.0.0`).

## Сервисы

| Бинарь | Зона ответственности | Порты и health-чек |
|---|---|---|
| [cmd/api](cmd/api) | gRPC-сервер, HTTP-шлюз `grpc-gateway`, auth rate limiter, офлайн-подпись MinIO | HTTP `HTTP_PORT` (`:8080`, `GET /healthz`), gRPC `GRPC_PORT` (`:9090`) |
| [cmd/ws-server](cmd/ws-server) | WebSocket: реестр клиентов, запись по gRPC, fan-out из стрима | HTTP `HTTP_PORT` (`:8081`, `GET /ws`, `GET /healthz`) |
| [cmd/outbox-processor](cmd/outbox-processor) | Ретрансляция transactional outbox (`LISTEN/NOTIFY` + fallback) и батчевая очистка `processed` | фоновый воркер (без HTTP/gRPC-сервера) |
| [cmd/migrate](cmd/migrate) | SQL-миграции `goose`, запускаются как Kubernetes Job перед сервисами | разовый CLI |

## Состояние

| Часть | Состояние |
|---|---|
| `api`: gRPC-сервисы, HTTP-шлюз, cookie-авторизация, per-IP auth rate limiting, `protovalidate`, маппинг ошибок, `X-Request-Id`, `/healthz` | готово |
| Схема и миграции (`20260908170300_rewrite_schema`, `20261217043000_add_message_idempotency_key`, `20261219140000_add_outbox_processed_cleanup_index`) | готово |
| `ws-server`: WebSocket на `net/http`, проверка `Origin` и cookie, gRPC-клиент к `api`, fan-out Redis Streams | готово |
| `outbox-processor`: пробуждение `LISTEN/NOTIFY` с авто-переподключением, fallback-тикер, drain loop, pipelined `XADD`, батчевый `UPDATE`, батчевая очистка `processed` (`outbox.Cleaner`) | готово |
| Голосовые сообщения: раздельный внутренний клиент MinIO + офлайн SigV4-подпись (`MINIO_PUBLIC_*`, `MINIO_REGION`) | готово (развёрнуто и проверено через MinIO `:8443` в [arcane-chat-deploy](https://github.com/D1sordxr/arcane-chat-deploy)) |
| Общая инфраструктура в [D1sordxr/packages](https://github.com/D1sordxr/packages) (`v1.0.0`) | готово (`app`, `log`, `postgres`, `redis`, `httpserver`) |
| Контейнеры (`FROM scratch`, uid `65532`) и публикация в приватный `ghcr.io` | готово ([images.yml](.github/workflows/images.yml)) |

## Конфигурация

Конфигурация читается строго из переменных окружения. Для локального запуска скопируйте шаблон (`cp local.env.example local.env`, файл в `.gitignore`); цели `make run*` подгружают `local.env` (тестовые значения по умолчанию). В кластере те же переменные приходят из `ConfigMap` и Kubernetes `Secret`, синхронизируемых из Vault через External Secrets Operator.

Ключевые переменные фич (помимо базовых `APP_ENV`, `HTTP_PORT`, `GRPC_PORT`, `HTTP_ALLOWED_ORIGINS`, `POSTGRES_*`, `REDIS_*`, `JWT_SECRET_KEY`, `AUTH_COOKIE_*`, `LOG_*`):

| Переменная | По умолчанию | Сервис | Описание |
|---|---|---|---|
| `MINIO_ENDPOINT` | *(обязательна)* | `api` | Внутренний S3-endpoint MinIO для health-check `ListBuckets` раз в 30с |
| `MINIO_USE_SSL` | `false` | `api` | Включить TLS для внутреннего подключения к MinIO |
| `MINIO_PUBLIC_ENDPOINT` | `MINIO_ENDPOINT` | `api` | Публичный хост/порт для офлайн presigned `PUT` URL (например `<host>:8443`) |
| `MINIO_PUBLIC_USE_SSL` | `MINIO_USE_SSL` | `api` | Использовать HTTPS в presigned `PUT` URL (`true` за TLS Gateway) |
| `MINIO_REGION` | `us-east-1` | `api` | Явный регион для офлайн SigV4-подписи без сетевого запроса bucket-location |
| `AUTH_COOKIE_TTL` | `48h` | `api` | Срок жизни auth-cookie и JWT внутри неё |
| `AUTH_RATE_LIMIT_REQUESTS` | `10` | `api` | Ёмкость token bucket на IP для `POST /v1/auth/login` и `/v1/auth/register` (`0` выключает) |
| `AUTH_RATE_LIMIT_WINDOW` | `1m` | `api` | Окно пополнения token bucket для авторизации |
| `AUTH_RATE_LIMIT_TRUST_PROXY` | `false` | `api` | Доверять `X-Forwarded-For` / `X-Real-IP` при работе за Gateway / reverse proxy |
| `OUTBOX_BATCH_SIZE` | `100` | `outbox-processor` | Размер батча выбираемых pending-строк (`FOR UPDATE SKIP LOCKED`) |
| `OUTBOX_POLL_INTERVAL` | `200ms` | `outbox-processor` | Страховочный интервал опроса поверх `LISTEN/NOTIFY` (`10s` в кластере) |
| `OUTBOX_BATCH_TIMEOUT` | `10s` | `outbox-processor` | Таймаут одного батча ретрансляции или очистки |
| `OUTBOX_CLEANUP_RETENTION` | `24h` | `outbox-processor` | Срок хранения `processed`-строк outbox (`0` отключает `outbox.Cleaner`) |
| `OUTBOX_CLEANUP_INTERVAL` | `1h` | `outbox-processor` | Периодичность прохода очистки устаревших `processed`-строк |
| `OUTBOX_CLEANUP_BATCH_SIZE` | `1000` | `outbox-processor` | Максимум `processed`-строк, удаляемых за один SQL-запрос |

## Запуск и тесты

`docker-compose` нет. В Kubernetes кластер поднимается из [arcane-cluster](https://github.com/D1sordxr/arcane-cluster), а PostgreSQL, Redis, MinIO и секреты из Vault разворачиваются из [arcane-chat-deploy](https://github.com/D1sordxr/arcane-chat-deploy).

```bash
cp local.env.example local.env
make run-migrate       # SQL-миграции с local.env
make run               # api с local.env: HTTP-шлюз :8080, gRPC :9090
make run-ws-server     # ws-server на :8081
make run-outbox-processor  # ретрансляция outbox в Redis Streams
make images            # локальная сборка arcane-chat/<service>:<IMAGE_TAG> (по умолчанию dev)
make check             # build-go, vet, test (-race -shuffle=on), lint (golangci-lint)
make test-integration  # Postgres + Redis + MinIO на testcontainers + outbox LISTEN/cleanup + полный E2E
make install-tools     # установка gowrap, mockgen, ifacemaker в ./bin
make generate          # перегенерация моков, интерфейсов и tracing-обёрток
```

SQL-миграции лежат в [migrations](migrations) (5 встроенных файлов `goose`, последняя — `20261219140000_add_outbox_processed_cleanup_index.sql` с индексом `idx_outbox_processed_updated_at`). Интеграционные тесты в [tests/integration](tests/integration) поднимают PostgreSQL, Redis и MinIO (образ с digest из `arcane-chat-deploy`) через `testcontainers-go` и проверяют ограничения схемы, идемпотентность, курсорную пагинацию, поиск пользователей (`user_search_test.go`), `LISTEN/NOTIFY` строго после `COMMIT` и батчевую очистку (`outbox_features_test.go`), отказ в загрузке голосовых с чужим типом или размером (`voice_upload_test.go`), fan-out Redis Streams и E2E-сценарий на двух репликах WebSocket.

## Контейнеры и CI

- **[Dockerfile](Dockerfile):** multi-stage сборка (`golang:1.27-alpine` → `scratch`, `CGO_ENABLED=0`, `USER 65532:65532`), общая для всех четырёх бинарей через `--build-arg SERVICE=<name>`. Отладка в Kubernetes — через `kubectl debug`, без shell.
- **[images.yml](.github/workflows/images.yml):** запускается на push в `main` (игнорируя коммиты только с `*.md`), теги `v*` и вручную (`workflow_dispatch`). Собирает и пушит `linux/amd64`-образы в приватный `ghcr.io` с тегами `sha-<7>`, `<semver>` и `latest` (для `main`):
  - `ghcr.io/d1sordxr/arcane-chat-api`
  - `ghcr.io/d1sordxr/arcane-chat-ws-server`
  - `ghcr.io/d1sordxr/arcane-chat-outbox-processor`
  - `ghcr.io/d1sordxr/arcane-chat-migrate`
- **[ci.yml](.github/workflows/ci.yml):** запускает `Build & Test` (проверка `go mod tidy`, `build`, `vet`, тесты `-race -shuffle=on` с покрытием), `Lint` (`gofmt`, `golangci-lint v2.16.0`) и `Integration` (`-tags=integration` на testcontainers).

## Поверхность REST

| Метод | Путь | RPC |
|---|---|---|
| `POST` | `/v1/auth/register` | `UserService.Register` (rate limit) |
| `POST` | `/v1/auth/login` | `UserService.Login` — выставляет auth-cookie (rate limit) |
| `POST` | `/v1/auth/logout` | `UserService.Logout` — очищает auth-cookie |
| `GET` | `/v1/auth/me` | `UserService.GetCurrentUser` |
| `GET` | `/v1/users` | `UserService.SearchUsers` — `query` (2–254 символа), `limit` (по умолчанию 20, максимум 100), `cursor` |
| `POST` | `/v1/chats` | `ChatService.CreateChat` |
| `GET` | `/v1/chats` | `ChatService.ListChatPreviews` |
| `POST` | `/v1/chats/{chat_id}/members` | `ChatService.AddMember` |
| `POST` | `/v1/chats/{chat_id}/messages` | `MessageService.SendMessage` |
| `GET` | `/v1/chats/{chat_id}/messages` | `MessageService.ListMessages` |
| `POST` | `/v1/chats/{chat_id}/voice-uploads` | `MessageService.CreateVoiceUpload` |
| `POST` | `/v1/chats/{chat_id}/voice-messages` | `MessageService.SendVoiceMessage` |

`UserService.ListUserChatIds` не имеет HTTP-маппинга: это внутренний gRPC-вызов из `ws-server`.

## Структура проекта

```text
.github/workflows/     # ci.yml (сборка/линт/интеграция) и images.yml (GHCR)
cmd/                   # точки входа: api, ws-server, outbox-processor, migrate
internal/
  domain/              # сущности, value objects, доменные ошибки (user, chat, message, outbox)
  application/         # use cases: user, chat, message, outbox (processor, relay, cleaner)
  infrastructure/      # apiclient, audio, config, jwt, minio (conn + signer), postgres (вкл. listener), redis, ws
  pkg/validate/        # хелперы protovalidate
  transport/
    grpc/              # хендлеры, интерсепторы, маппинг ошибок
    gateway/           # HTTP-сервер grpc-gateway: cookie, auth rate limiting, CORS, логи, /healthz
    ws/                # WebSocket-сервер net/http: cookie, проверка Origin, gRPC-запись, fan-out, /healthz
migrations/            # 5 встроенных SQL-миграций goose (последняя: 20261219140000)
pkg/gowrap/            # шаблон tracing-обёрток
tests/integration/     # интеграционные тесты PostgreSQL, outbox LISTEN/cleanup, Redis Stream и E2E (testcontainers)
```

## Технологии

Go 1.27 · gRPC · grpc-gateway v2 · protovalidate · gorilla/websocket · pgx v5 · go-redis v9 · MinIO Go v7 · goose v3 · log/slog · testcontainers-go · [arcane-chat-contracts](https://github.com/D1sordxr/arcane-chat-contracts) · [D1sordxr/packages](https://github.com/D1sordxr/packages)

## Лицензия

MIT, см. [LICENSE](LICENSE).
