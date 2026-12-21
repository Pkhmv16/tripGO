 # TripGO - HTTP, gRPC и события

Лабораторные работы 1-5: API поездок и координат по HTTP и gRPC, PostgreSQL, фоновый опрос координат, события и команды Kafka, observability.

## Подготовка окружения

Команды выполняются из корня репозитория в Linux или WSL. Нужны Go версии из `go.mod`, GNU Make, Docker, `tripgoctl` и `golangci-lint` v2. Для тестов с `-race` нужен C-компилятор, например GCC. Для ручной проверки gRPC нужен `grpcurl`.

Поднимите окружение:

```bash
tripgoctl cluster start
tripgoctl environment start
tripgoctl connect
```

Окружение лабораторной работы 5 задано в `environment.toml`. `tripgoctl` генерирует `.env` с адресами PostgreSQL, коллектора, Push Service и Kafka. Создайте рядом в корне репозитория `.env.local` и добавьте дополнительные настройки сервиса:

```dotenv
HTTP_READ_TIMEOUT=10s
HTTP_READ_HEADER_TIMEOUT=5s
HTTP_WRITE_TIMEOUT=15s
HTTP_IDLE_TIMEOUT=60s
HTTP_MAX_BODY_BYTES=1048576
DATABASE_ROLLBACK_TIMEOUT=3s
IDEMPOTENCY_TTL=24h
```

Используйте `DATABASE_URL`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `PUSH_GRPC_ADDR` и `BROKER_BROKERS`, выданные для текущего окружения. `.env.example` служит справочником настроек; адреса в нём не заменяют значения из `tripgoctl`. Ссылки на Redpanda Console, Jaeger и Grafana выводит `tripgoctl connect`.

Makefile читает сначала `.env`, затем `.env.local`: значения из `.env.local` имеют приоритет. При повторной генерации `.env` дополнительные настройки остаются в `.env.local`.

Примените миграции и запустите сервис:

```bash
make migrate
make run
```

`make run` передаёт настройки из обоих файлов в окружение процесса. Сам сервис читает переменные окружения; для прямого `go run ./cmd/service` их нужно предварительно экспортировать.

## Конфигурация

Полный справочник настроек находится в [`.env.example`](.env.example). Параметры можно переопределять в `.env.local`; интервалы и таймауты OpenTelemetry имеют значения по умолчанию.

## HTTP API

Контракт: [`contracts/openapi/trip-service.openapi.yaml`](contracts/openapi/trip-service.openapi.yaml).

| Метод | Маршрут | Назначение |
|---|---|---|
| `POST` | `/api/v1/trips` | Создать поездку; поддерживает `Idempotency-Key` |
| `GET` | `/api/v1/trips/{tripId}` | Получить поездку |
| `POST` | `/api/v1/trips/{tripId}/finish` | Завершить активную поездку |
| `POST` | `/api/v1/trips/{tripId}/positions` | Сохранить координату активной поездки |
| `GET` | `/api/v1/trips/{tripId}/positions` | Получить маршрут по `recorded_at`, затем `id` |
| `GET` | `/health` | Проверить работу HTTP-сервера |
| `GET` | `/ready` | Проверить доступность PostgreSQL |

Ошибки возвращаются в формате `application/problem+json`: валидация - `400`, отсутствующая поездка - `404`, занятый водитель, повторное завершение и конфликт ключа - `409`. Внутренняя ошибка получает `500` без деталей ошибки в ответе.

## gRPC API

Контракт: [`contracts/proto/trip/v1/trip_service.proto`](contracts/proto/trip/v1/trip_service.proto). Сервис `tripgo.trip.v1.TripService` слушает `GRPC_ADDR` (по умолчанию `:9091`) параллельно с HTTP и вызывает те же usecase.

| Метод | Назначение |
|---|---|
| `CreateTrip` | Создать поездку |
| `GetTrip` | Получить поездку |
| `FinishTrip` | Завершить поездку |
| `AddPosition` | Сохранить координату |
| `ListPositions` | Получить координаты с необязательными `from`, `to` и `limit` |

| Ошибка | gRPC-код |
|---|---|
| Валидация | `INVALID_ARGUMENT` |
| Поездка не найдена | `NOT_FOUND` |
| Поездка уже завершена | `FAILED_PRECONDITION` |
| Водитель занят | `ALREADY_EXISTS` |
| Внутренняя ошибка | `INTERNAL`, без деталей |

Маппинг собран в `internal/grpc/domainerror`. Включены recover, логирование, трассировка и метрики, а также `grpc_health_v1` и reflection.

```bash
grpcurl -plaintext localhost:9091 list
grpcurl -plaintext -d '{"trip_id":"<trip_id>"}' localhost:9091 tripgo.trip.v1.TripService/GetTrip
```

## Kafka

| Топик | Назначение | Ключ | Заголовки |
|---|---|---|---|
| `trip.events.v1` | Событие `trip.completed` после завершения поездки | `trip_id` | `event_type`, `event_id`, `content-type: application/json`, W3C TraceContext |
| `trip.commands.v1` | Команда создания поездки, группа `trip-service` | `driver_id` | `content-type: application/json`, W3C TraceContext при наличии |
| `trip.commands.v1.dlq` | Необработанные команды | Исходный ключ | Исходные заголовки и `dlq.*` |

Тела сообщений - JSON. Время передаётся в RFC 3339 UTC, деньги - целые рубли. Неизвестные поля входящей команды игнорируются. Событие содержит `event_id`, `event_type`, `trip_id`, `user_id`, `driver_id`, `price`, `started_at`, `finished_at`, `occurred_at`. `event_id` - UUID, одинаковый в теле и заголовке.

Команды публикуются через Redpanda Console по ссылке из `tripgoctl connect`. Пример Value:

```json
{
  "command_id": "3a7c1e55-2f90-4b6d-9a11-6d4e0f2b8c73",
  "user_id": "5cb72c04-7650-45c9-a79b-bcdba0631e0c",
  "driver_id": "8860b315-ec86-42eb-a17c-7c163d721ff5",
  "start_point": {"latitude": 59.9398, "longitude": 30.3146},
  "end_point": {"latitude": 59.929, "longitude": 30.3626},
  "price": 1450,
  "issued_at": "2026-12-06T12:00:00Z"
}
```

В Key укажите `driver_id`, в Headers - `content-type: application/json`. Для новой независимой проверки используйте новые `command_id` и `driver_id`.

### Обработка команд и ошибок

Автокоммит отключён. Партиции обрабатываются параллельно с лимитом `CONSUMER_WORKERS`, сообщения одной партиции - последовательно. Поездка, начальная история и запись `processed_commands` сохраняются одной транзакцией. Транзакционная блокировка по `command_id` защищает от одновременных дублей.

| Результат | Действие | `tripgo.commands.consumed{result}` |
|---|---|---|
| Новая валидная команда | Создать поездку, затем подтвердить offset | `ok` |
| Повторный `command_id` | Вернуть существующую поездку, подтвердить offset | `duplicate` |
| Ошибка JSON, валидации, занятый водитель или ошибка БД | Отправить исходное сообщение в DLQ, затем подтвердить offset | `dlq` |

Ошибки бизнес-обработки сразу направляются в DLQ. Там сохраняются исходные тело и ключ, добавляются `dlq.reason`, `dlq.error`, `dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`, `dlq.occurred_at`. Ошибка логируется с уровнем `Error`. При ошибке публикации в DLQ или коммита offset consumer приостанавливает только проблемную партицию. Через `CONSUMER_POLL_ERROR_DELAY` он снова читает её с проблемного сообщения. Остальные партиции продолжают работу. Если публикация в DLQ прошла, но коммит не подтвердился, запись в DLQ может повториться.

### Настройки Kafka

Адрес `BROKER_BROKERS` берётся из `.env`. Остальные параметры можно переопределить в `.env.local`:

```dotenv
TRIP_EVENTS_TOPIC=trip.events.v1
TRIP_COMMANDS_TOPIC=trip.commands.v1
TRIP_COMMANDS_DLQ_TOPIC=trip.commands.v1.dlq
CONSUMER_GROUP=trip-service
CONSUMER_WORKERS=4
BROKER_PUBLISH_TIMEOUT=3s
CONSUMER_POLL_ERROR_DELAY=1s
CONSUMER_LAG_TIMEOUT=2s
```

Для проверки отправьте валидную команду, её дубль и `{"broken":true}`. Убедитесь, что создана одна поездка, невалидное сообщение попало в DLQ, следующая валидная команда обрабатывается, а лаг группы возвращается к нулю. После завершения поездки через API проверьте событие в `trip.events.v1`.

## Архитектура

HTTP/gRPC-хендлеры и Kafka consumer вызывают usecase, которые работают с PostgreSQL через интерфейсы репозиториев и `TxManager`. Сборка зависимостей находится в `internal/container`. Домен не зависит от транспорта, protobuf и драйвера БД; правила импортов проверяет `depguard`.

Изменения usecase в работе 4 связаны с командами, событиями и фильтрами координат, а не с заменой push-транспорта.

## Опрос координат и Push Service

Сканер последовательно выбирает устаревшие активные поездки батчами и передаёт их ограниченной очереди с дедупликацией. Воркеры запрашивают координаты через gRPC `PushService.SendPush` с `kind=REQUEST_POSITION`, `recipient_id=driver_id` и `data.trip_id`.

Гейтвей `internal/gateway/push` создаёт одно gRPC-соединение по адресу `PUSH_GRPC_ADDR` и использует его для всех вызовов. Ошибки `UNAVAILABLE`, `DEADLINE_EXCEEDED` и `RESOURCE_EXHAUSTED` сохраняют свой код в логах и метрике `rpc.client.duration`.

При shutdown HTTP и gRPC завершают запросы, consumer перестаёт брать новые сообщения и дорабатывает текущие, сканер останавливается, очередь и воркеры завершают работу. Общий бюджет задаёт `SHUTDOWN_TIMEOUT`. Для gRPC используется `GracefulStop` с принудительной остановкой по истечении бюджета; затем закрываются клиенты, телеметрия и пул БД.

## Устойчивость

Push Service и Kafka используют экспоненциальный backoff. Для каждого сервиса параметры задаются отдельно с префиксом `PUSH_` или `BROKER_`. По умолчанию:

- `RETRY_MAX_ATTEMPTS=3` - до трёх попыток, включая первую
- `BACKOFF_INITIAL=100ms`, `BACKOFF_MULTIPLIER=2` - первая задержка 100 мс, каждая следующая вдвое больше
- `BACKOFF_JITTER=0.2`, `BACKOFF_MAX=2s` - случайное отклонение до 20% в обе стороны, итоговая задержка не превышает 2 секунд

**Push Service.** Повторяем вызов при `UNAVAILABLE`, `DEADLINE_EXCEEDED` и `RESOURCE_EXHAUSTED`, пока остаётся время. При `RESOURCE_EXHAUSTED` учитываем `Retry-After`, если он передан. При `INVALID_ARGUMENT` завершаем задачу сразу.

Все воркеры одного экземпляра сервиса используют общий token bucket. Каждая попытка `SendPush` расходует один токен. По умолчанию бакет вмещает 40 токенов (`PUSH_RATE_LIMIT_BURST`) и пополняется на 20 токенов в секунду (`PUSH_RATE_LIMIT_RPS`). Если токены закончились, воркер ждёт, чтобы пережить короткий всплеск нагрузки. На ожидание токена, задержки и все вызовы вместе отводится `PUSH_REQUEST_TIMEOUT=1s`. Когда время или попытки закончились, воркер фиксирует ошибку и переходит к следующей задаче.

**Circuit Breaker.** Все воркеры одного экземпляра сервиса используют общий брейкер для Push Service. По умолчанию после 3 ошибок подряд (`PUSH_BREAKER_FAILURES`) он переходит из `closed` в `open` и сразу отклоняет новые вызовы. Учитываются `UNAVAILABLE`, `DEADLINE_EXCEEDED` и `INTERNAL`.

Через 10 секунд (`PUSH_BREAKER_OPEN_DURATION`) следующий вызов переводит брейкер в `half-open`. После 2 успешных проб (`PUSH_BREAKER_SUCCESSES`) он возвращается в `closed`. При сбое пробы брейкер снова открывается. Переходы видны в счётчике `tripgo.circuitbreaker.transitions` с атрибутами `operation=push.send`, `from` и `to`.

**Kafka.** Повторяем публикацию при временных ошибках брокера, сетевых таймаутах и обрывах соединения. Общий бюджет одной серии попыток задаёт `BROKER_PUBLISH_TIMEOUT=3s`.

## Вариант A. Transactional Outbox

`FinishTrip` в одной транзакции обновляет поездку, записывает историю статуса и сохраняет `trip.completed` в `outbox_events`. После коммита клиент получает ответ, даже если Kafka недоступна.

По умолчанию фоновый воркер раз в секунду (`OUTBOX_POLL_INTERVAL`) выбирает до 100 готовых событий (`OUTBOX_BATCH_SIZE`). `FOR UPDATE SKIP LOCKED` позволяет репликам пропускать занятые записи. Для каждой поездки воркер берёт только самое раннее неопубликованное событие, чтобы сохранить порядок.

После подтверждения Kafka воркер заполняет `published_at`. При ошибке он увеличивает `attempts`, сохраняет `last_error` и назначает `next_attempt_at` по правилам backoff для Kafka. Если сервис упадёт после отправки, но до коммита, событие может прийти повторно с тем же `event_id`.

## Проверки и генерация

```bash
make generate
make lint
make test
```

`make generate` обновляет OpenAPI и protobuf-код в `internal/generated`. При первом запуске он скачивает `protoc` 36.2 со стандартными `.proto` в `bin/` и проверяет SHA-256 архива. Последующие запуски используют локальную копию. Результат генерации хранится в Git.

Для интеграционных тестов, включая Kafka -> consumer -> PostgreSQL, задайте адрес брокера из `tripgoctl connect`:

```bash
TEST_BROKER_BROKERS=localhost:25092 make test-integration
```

Без `TEST_BROKER_BROKERS` Kafka-тест пропускается. Он использует временные топики, которые удаляются после проверки; PostgreSQL поднимается через `testcontainers-go`.

Unit-тесты запускаются с `-race` и покрытием, не требуют работающей БД и брокера. Интеграционные тесты отделены тегом `integration`: проверяют транзакции, координаты, создание поездок, дубли команд и DLQ.

Моки генерируются через `go:generate` в `mocks_test.go` рядом с кодом и хранятся в репозитории. Для их обновления:

```bash
go generate ./internal/usecase/... ./internal/http/... ./internal/grpc/... ./internal/consumer/... ./internal/infra/kafka/... ./internal/worker/...
```

## Мутационное тестирование

Дополнительное задание выполнено через Gremlins v0.6.0 для `internal/domain/...` и `internal/usecase/...`. Отчёты исходного и контрольного прогонов, разбор результатов и команды повторения находятся в [`docs/mutation/README.md`](docs/mutation/README.md).

## Observability

Трейсы и метрики отправляются через OpenTelemetry SDK по OTLP в коллектор. Адрес и протокол задаются `OTEL_EXPORTER_OTLP_ENDPOINT` и `OTEL_EXPORTER_OTLP_PROTOCOL`. Интервал экспорта метрик задаётся `OTEL_METRIC_EXPORT_INTERVAL` и по умолчанию составляет 5 секунд.

В ресурс добавляются `service.name`, `service.version`, `service.namespace` и `deployment.environment`. Ссылки на Jaeger, Grafana и Prometheus выводит `tripgoctl connect`.

### Логи и трейсы

Логи пишутся через `slog` в JSON, внутри спанов содержат `trace_id` и `span_id`. Входящие запросы, usecase, SQL и исходящие вызовы имеют спаны; восстановленные паники и внутренние ошибки логируются.

gRPC передаёт W3C TraceContext через metadata, Kafka - через заголовки. Producer создаёт `publish`, consumer извлекает контекст и продолжает трейс спаном `consume`, затем идут спаны usecase и PostgreSQL.

Для ручной проверки в Console заголовок `traceparent` готового события перенесён в новую валидную команду. В Jaeger под одним Trace ID видна цепочка `publish -> consume -> trip.create_from_command -> INSERT -> COMMIT`. Это проверка связи контекстов между разными топиками, автоматического переноса событий в команды нет; `trace_id` в тело JSON не добавляется.

### Метрики

| Метрика OpenTelemetry | Тип | Атрибуты |
|---|---|---|
| `rpc.server.duration` | Histogram, секунды | `rpc.method`, `rpc.grpc.status_code` |
| `rpc.client.duration` | Histogram, секунды | `rpc.method`, `rpc.grpc.status_code` |
| `messaging.publish.duration` | Histogram, секунды | `messaging.destination.name` |
| `tripgo.events.published` | Counter | `event_type`, `result=ok/error` |
| `tripgo.commands.consumed` | Counter | `result=ok/duplicate/dlq` |
| `tripgo.consumer.lag` | Observable gauge, сумма лага партиций топика для группы | - |

Метрики HTTP, БД, поездок и worker pool предыдущих работ сохранены. Бизнес-счётчики поездок увеличиваются после коммита.

В Grafana Explore с источником Prometheus:

```promql
sum by (result) (tripgo_commands_consumed_total)
```

```promql
tripgo_consumer_lag
```

В представлении Prometheus counter получает суффикс `_total`. Лаг группы после обработки всех команд должен возвращаться к нулю.

## Docker

```bash
docker build -f deploy/Dockerfile -t trip-service:lab5 .
```

При запуске контейнера передайте переменные окружения с доступными из контейнера адресами PostgreSQL, OTLP, Push gRPC и Kafka. Адреса `localhost` из хостового `.env` внутри контейнера указывают на сам контейнер.
