# Trip Service

Учебный сервис для лабораторной работы 1: HTTP API поверх PostgreSQL.

## Требования

- Go 1.24+
- Docker (для локального окружения через tripgoctl)
- tripgoctl (см. репозиторий course-infra)

## Запуск

1. Скопировать `environment.toml` в корень репозитория (уже сделано).
2. Поднять окружение:
   tripgoctl cluster start
   tripgoctl environment start
   tripgoctl connect
3. Загрузить переменные окружения в текущую сессию терминала:
   export $(grep -v '^#' .env | xargs)
4. Накатить миграции:
   make migrate
5. Запустить сервис:
   make run

Сервис слушает адрес из `HTTP_ADDR` (по умолчанию `:8080`).

## Переменные окружения

| Переменная | Назначение |
|---|---|
| `HTTP_ADDR` | адрес, на котором слушает HTTP-сервер |
| `DATABASE_URL` | строка подключения к PostgreSQL |
| `LOG_LEVEL` | уровень логирования |
| `SHUTDOWN_TIMEOUT` | таймаут graceful shutdown |
| `DATABASE_MAX_CONNS`, `DATABASE_MIN_CONNS` | размер пула соединений |
| `DATABASE_CONNECT_TIMEOUT`, `DATABASE_QUERY_TIMEOUT` | таймауты на подключение и запросы |
| `DATABASE_MAX_CONN_LIFETIME` | время жизни соединения в пуле |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | адрес OTLP-коллектора, куда сервис отправляет трейсы и метрики |
| `OTEL_EXPORTER_OTLP_PROTOCOL` | протокол экспорта в коллектор |
| `OTEL_TRACES_SAMPLER` | стратегия сэмплирования трейсов |
| `POSITION_CHECK_INTERVAL` | период тикера сканера устаревших поездок |
| `POSITION_STALE_AFTER` | сколько без координат поездка считается устаревшей |
| `POSITION_WORKERS` | число воркеров, опрашивающих устройства |
| `POSITION_QUEUE_SIZE` | ёмкость очереди задач |
| `PUSH_TRANSPORT` | реализация гейтвея Push Service: `grpc` (по умолчанию) или `http` |
| `PUSH_HTTP_URL` | адрес Push Service по HTTP (нужен при `PUSH_TRANSPORT=http`) |
| `PUSH_GRPC_ADDR` | адрес Push Service по gRPC (нужен при `PUSH_TRANSPORT=grpc`) |
| `PUSH_REQUEST_TIMEOUT` | таймаут одного вызова в Push Service |
| `GRPC_ADDR` | адрес gRPC-сервера |
| `BROKER_BROKERS` | адреса брокеров через запятую |
| `TRIP_EVENTS_TOPIC`, `TRIP_COMMANDS_TOPIC`, `TRIP_COMMANDS_DLQ_TOPIC` | топики событий, команд и DLQ |
| `CONSUMER_GROUP` | consumer-группа |
| `CONSUMER_CONCURRENCY` | сколько сообщений одновременно обрабатывается по всем партициям |

## Команды

- `make migrate` — накатить миграции
- `make migrate-down` — откатить миграции
- `make run` — запустить сервис локально
- `make generate` — сгенерировать код по OpenAPI-контракту
- `make build` — собрать бинарник
- `make test` — прогнать тесты с `-race`

## Решения

### Уровень изоляции транзакций

Выбран `Read Committed` — уровень изоляции по умолчанию в PostgreSQL. Он подходит, потому что невозможность двух активных поездок у водителя обеспечивается частитным уникальным индексом. 

### Менеджер транзакций

Реализован в `internal/db/tx_manager.go`. Интерфейс `TxManager.Do(ctx, fn)`:
- открывает транзакцию через `pgxpool.BeginTx`;
- кладёт её в `context.Context` через приватный ключ `txKey{}`, чтобы репозитории могли достать транзакцию из контекста, не получая её отдельным параметром;
- если `fn` вернула `nil` — коммитит, если ошибку или паникует — откатывает;
- вложенный вызов `Do` внутри уже открытой транзакции переиспользует её же, не открывая вторую (проверяется наличием транзакции в контексте перед началом новой).

Репозитории получают исполнителя запросов (`Executor`) через `ExecutorFromContext`: если в контексте есть транзакция — используют её, иначе — пул соединений напрямую.

### Запрет двух активных поездок у одного водителя

Обеспечен частичным уникальным индексом:
sql
```
CREATE UNIQUE INDEX trips_driver_active_uidx
    ON trips (driver_id)
    WHERE status = 'active';
```
Уникальность проверяется только среди строк со статусом active, поэтому у водителя может быть много завершённых поездок, но не больше одной активной 
одновременно. Проверка и вставка строки происходят в PostgreSQL как одно неразделимое действие, поэтому при двух одновременных запросах база сама 
гарантированно пропустит только один INSERT, а второй получит ошибку. Это отличается от проверки SELECT перед INSERT в коде: между этими двумя отдельными 
запросами есть промежуток времени, в который может успеть вклиниться второй параллельный запрос.

### Защита от гонки при завершении поездки

`UPDATE trips SET status = 'completed', ... WHERE id = ? AND status = 'active'` — обновление срабатывает только если поездка ещё активна. Если строка не была обновлена (`RowsAffected() == 0`), выполняется дополнительное чтение, чтобы различить два случая: поездки нет вообще (`404 trip_not_found`) или она уже завершена (`409 trip_completed`).

## Опрос устаревших поездок

Пока поездка активна, устройство водителя шлёт координаты. Если по поездке давно нет координат, сервис сам просит устройство прислать её через Push Service.

### Схема

```
тикер (POSITION_CHECK_INTERVAL)
   │
сканер ── ListStale (один SQL) ──> очередь (канал, POSITION_QUEUE_SIZE)
                                      │   + pending: «сейчас в очереди»
                                      |
                        воркеры (POSITION_WORKERS) ──> Push Service (REQUEST_POSITION)
                                      ^
хендлер координаты ── Cancel(trip_id) ┘  (убирает поездку из pending)
```

- **Сканер:** одна горутина с тикером. На каждом тике берёт из БД активные поездки, у которых с последней координаты (или с `started_at`) прошло больше `POSITION_STALE_AFTER`. Условие по времени считается в SQL, самые давно молчащие идут первыми. Обход идёт в той же горутине, поэтому тики не накладываются.
- **Очередь:** буферизованный канал плюс `pending` под мьютексом. Проверка `pending` и вставка в канал выполняются в одной критической секции, поэтому одна поездка не может оказаться в очереди дважды.
- **Отмена:** когда приходит координата, хендлер убирает поездку из `pending`. Воркер, достав задачу, видит, что её нет в `pending`, и в Push Service не идёт.
- **Воркеры:** фиксированное число, запускаются при старте. Горутина на поездку не создаётся. Каждая задача с таймаутом `PUSH_REQUEST_TIMEOUT`, ошибка Push Service логируется и не останавливает воркер.
- **Повторный пуш:** отметку об отправке не храним, поэтому, если устройство не ответило, поездка попадёт в выборку на следующем тике. Период тикера и есть пауза между пушами.

### Что будет при исчерпании очереди

Постановка не блокируется. Если очередь заполнена, поездка не ставится, растёт `tripgo.stale_checks{result="dropped"}` и пишется лог `Warn`. Поездка не теряется: она всё ещё без координат и попадёт в выборку на следующем тике. Сканер при этом продолжает работать, HTTP-ручки отвечают как обычно.

### Остановка

1. HTTP-сервер перестаёт принимать запросы и дожидается текущих.
2. Сканер останавливается, новых задач нет.
3. Очередь закрывается, воркеры дорабатывают остаток в пределах `SHUTDOWN_TIMEOUT`.
4. Закрываются пул БД и телеметрия.

### Индекс

`trips_active_last_activity_idx`: частичный (`WHERE status = 'active'`) по выражению `COALESCE(last_position_at, started_at)`. Запрос использует то же выражение, поэтому планировщик берёт Index Scan без отдельной сортировки.

### Метрики

`tripgo.stale_checks{result}`, `tripgo.position_requests{result}`, `tripgo.position_requests.duration`, `tripgo.position_requests.queue.size`, `tripgo.position_requests.workers.active`, `tripgo.positions.saved`.


## Архитектура

### Слои и зависимости

| Слой | Пакет | Ответственность |
|---|---|---|
| Домен | `internal/domain/trip` | модель `Trip`, переходы статусов (`Finish`), валидация, доменные ошибки, `ValidationError` |
| Usecase | `internal/usecase/trip/{create,get,finish}` | сценарий: транзакция, вызов репозиториев, метрики и бизнес-логи |
| Транспорт HTTP | `internal/http/trip/{create,get,finish,addposition,listpositions}`, `server`, `response`, `middleware` | разбор запроса, вызов usecase, формирование ответа |
| Транспорт gRPC | `internal/grpc/trip/{create,get,finish,addposition,listpositions}`, `server`, `interceptor`, `convert` | gRPC-сервер, interceptor'ы (tracing, logging, metrics, recover), конвертация proto <-> домен |
| Маппинг ошибок | `internal/http/domainerror` | единственное место, где доменная ошибка превращается в `Problem` |
| Репозиторий | `internal/repository/trip` | SQL через squirrel, реализует интерфейсы usecase |
| Фоновые компоненты | `internal/worker/positions` | сканер по тикеру, ограниченная очередь с дедупликацией, пул воркеров |
| Гейтвей | `internal/gateway/push` | HTTP-клиент Push Service за интерфейсом pusher |
| Producer | `internal/gateway/tripevents` | публикация `TripCompletedEvent` в Kafka |
| Consumer | `internal/consumer/tripcommands` | обработка `CreateTripCommand` из Kafka, DLQ |
| Инфраструктура | `internal/infra/postgres`, `postgres/transaction`, `telemetry` | пул pgx, менеджер транзакций, OpenTelemetry и slog |
| Сборка | `internal/container` | единственное место, где создаются пул и репозитории |


Зависимости направлены внутрь: транспорт (HTTP, gRPC, consumer) и репозитории знают про usecase, usecase знает про домен, домен не знает ни про кого. Proto-типы не протекают в домен и usecase — конвертация лежит в `internal/grpc/convert`.

```
cmd/service (main)
      │
internal/container ── собирает все зависимости вручную
      │
internal/http/*  ──>  internal/usecase/*  ──>  internal/domain/trip
      |
internal/grpc/*   ──>  internal/usecase/*  ──>  internal/domain/trip
      |─ internal/consumer/tripcommands ──> internal/usecase/trip/createfromcommand
                                                        │
                                                        |──> internal/repository/trip (inbox + create)
                              ^
internal/repository/trip ─────|  (реализует интерфейсы usecase)
internal/infra/postgres, transaction, telemetry

internal/worker/positions ──> internal/domain/trip
      │  (staleLister, pusher — интерфейсы в пакете-потребителе)
      |── repository/trip (ListStale)
      |── internal/gateway/push  ──> Push Service (HTTP)

internal/gateway/tripevents ──> internal/infra/kafka (producer)
internal/consumer/tripcommands ──> internal/infra/kafka (consumer)
```
### Интерфейсы

Интерфейсы лежат в `contract.go` пакета-потребителя и неэкспортируемы (`tripRepository`, `historyRepository`, `txManager`, `metrics`, `pusher`, `staleLister`, `processor`, `dlqProducer`). Потребитель сам описывает, что ему нужно, поэтому интерфейсы узкие: `get` знает только `GetByID`, `create` только `Create`. Реализаций может быть несколько (Postgres, мок в тестах), а потребности usecase остаются прежними. Моки генерирует `mockgen` через `go:generate` в `mocks_test.go` рядом с кодом.

В лабораторной работе 4 добавлен второй транспорт (gRPC) и consumer Kafka. Они вызывают те же usecase, бизнес-логика не дублировалась, интерфейсы в contract.go не менялись. При переводе push-гейтвея на gRPC интерфейс pusher остался прежним — поменялась только реализация (grpc_client.go), usecase и пул воркеров не правились.


### Ошибки

Домен возвращает типизированные ошибки (`ErrTripNotFound`, `ErrTripCompleted`, `ErrDriverBusy`, `*ValidationError`) и ничего не знает про транспорт.

HTTP-слой: хендлер передаёт ошибку в `response.Error`, который вызывает `domainerror.Problem(err)`. Там единственный `switch` по `errors.Is` / `errors.As`. Неизвестные ошибки дают `500 internal_error` без деталей в теле, подробности попадают только в лог.

gRPC-слой: обработчик вызывает `domainerror.Wrap(ctx, log, err)`, который делает тот же `switch` и превращает ошибку в `status.Error` с нужным кодом (`INVALID_ARGUMENT`, `NOT_FOUND`, `FAILED_PRECONDITION`, `ALREADY_EXISTS`, `INTERNAL`). Детали `INTERNAL` уходят в лог, наружу — только «internal error».

### Observability

- **Логи:** `log/slog`, JSON, stdout, логгер передаётся зависимостью. В запись добавляются `trace_id` и `span_id`, если она сделана внутри спана. HTTP-middleware пишет одну запись `request handled` на запрос: `Info` для 2xx и 4xx, `Error` для 5xx. gRPC-логгер пишет `grpc request handled` с методом, кодом и длительностью.
- **Трейсы:** OTLP-экспорт. Корневой спан для HTTP — `{method} {route}`, для gRPC — `{full_method}`. Спаны БД создаёт `otelpgx` на уровне пула. Вызовы gRPC и Kafka оборачиваются в спаны через interceptor'ы и заголовок `traceparent`. Consumer продолжает трейс producer'а через `traceparent` из заголовков сообщения.
- **Метрики:**
  - HTTP: `http.server.request.duration`, `http.server.active_requests`
  - БД: `db.client.operation.duration`
  - gRPC: `rpc.server.duration`, `rpc.client.duration`
  - Kafka: `messaging.publish.duration`, `tripgo.events.published`, `tripgo.commands.consumed`, `tripgo.consumer.lag`
  - Бизнес: `tripgo.trips.created`, `tripgo.trips.completed`, `tripgo.positions.saved`, `tripgo.stale_checks`, `tripgo.position_requests`
- **Middleware:** HTTP-порядок — `Recover -> Tracing -> Logging -> Metrics -> роутер`. gRPC-порядок interceptor'ов — `Tracing -> Logging -> Metrics -> Recover` (`Recover` ближе к обработчику, чтобы остальные видели `INTERNAL`, а не падение).
- В `http.route` попадает только шаблон (`/api/v1/trips/{tripId}`). Реальный id дал бы неограниченное число значений лейбла (высокая кардинальность) и раздул бы хранилище метрик.
- Недоступность коллектора не влияет на работу сервиса: экспорт идёт в фоне.

## Лабораторная работа 4: gRPC и события

### Подготовка

```bash
go get -tool google.golang.org/protobuf/cmd/protoc-gen-go
go get -tool google.golang.org/grpc/cmd/protoc-gen-go-grpc
go get github.com/twmb/franz-go/pkg/kgo github.com/twmb/franz-go/pkg/kadm
go mod tidy
make generate   # сгенерированный код в internal/generated коммитим
make migrate    # таблица processed_commands
```

### gRPC

Сервис `tripgo.trip.v1.TripService` (`contracts/proto/trip/v1/trip_service.proto`), слушает `GRPC_ADDR`.
Включены `grpc_health_v1` и reflection, поэтому работает `grpcurl -plaintext localhost:9091 list`.

| Метод | HTTP-аналог |
|---|---|
| `CreateTrip` | `POST /api/v1/trips` |
| `GetTrip` | `GET /api/v1/trips/{id}` |
| `FinishTrip` | `POST /api/v1/trips/{id}/finish` |
| `AddPosition` | `POST /api/v1/trips/{id}/positions` |
| `ListPositions` | `GET /api/v1/trips/{id}/positions` |

Оба транспорта вызывают одни и те же usecase. Конвертация proto ↔ домен лежит в `internal/grpc/convert`,
сгенерированные типы дальше gRPC-слоя не уходят. Interceptor'ы: `Tracing -> Logging -> Metrics -> Recover`
(`Recover` ближе всех к обработчику, чтобы остальные видели `INTERNAL`, а не падение).
Остановка: `GracefulStop` в общем shutdown вместе с HTTP, по таймауту `SHUTDOWN_TIMEOUT` — принудительный `Stop`.

| Доменная ошибка | gRPC | HTTP |
|---|---|---|
| валидация | `INVALID_ARGUMENT` | 400 |
| `ErrTripNotFound` | `NOT_FOUND` | 404 |
| `ErrTripCompleted` | `FAILED_PRECONDITION` | 409 |
| `ErrDriverBusy` | `ALREADY_EXISTS` | 409 |
| прочее | `INTERNAL` | 500 |

Маппинг собран в одном месте: `internal/grpc/domainerror`. В proto нет различия «поля нет» и «ноль» для
`price` (proto3 без `optional`), поэтому через gRPC цена 0 допустима без явной передачи.

### Push Service по gRPC

Меняется только реализация гейтвея (`internal/gateway/push/grpc_client.go`); интерфейс `pusher` в
`worker/positions`, usecase и пул воркеров не менялись. Клиент создаётся один раз при старте, соединение
переиспользуется, на каждый вызов `context.WithTimeout(PUSH_REQUEST_TIMEOUT)`. `UNAVAILABLE`, `DEADLINE_EXCEEDED`,
`RESOURCE_EXHAUSTED` различаются в логах (клиентский interceptor) и в метрике `rpc.client.duration` по лейблу
`rpc.grpc.status_code`.

HTTP-реализация гейтвея оставлена, выбор по `PUSH_TRANSPORT` (`grpc` по умолчанию). Так можно быстро
вернуться на HTTP, если gRPC-эндпоинт соседа недоступен.

### Топики, ключи, заголовки

| | `trip.events.v1` | `trip.commands.v1` | `trip.commands.v1.dlq` |
|---|---|---|---|
| Кто пишет | наш сервис | руками через Redpanda Console | наш сервис |
| Сообщение | `TripCompletedEvent` | `CreateTripCommand` | исходное сообщение как есть |
| Ключ | `trip_id` | `driver_id` | ключ исходного сообщения |
| Заголовки | `event_type`, `event_id`, `content-type` | `content-type` | исходные + `dlq.*` |

Заголовки DLQ: `dlq.reason` (`invalid_json`, `validation_failed`, `driver_busy`, `internal_error`), `dlq.error`,
`dlq.original_topic`, `dlq.original_partition`, `dlq.original_offset`, `dlq.occurred_at`.
Ключ команд — `driver_id`: команды одного водителя попадают в одну партицию и обрабатываются по порядку, а
порядок важен, потому что у водителя может быть только одна активная поездка.

### Как consumer обрабатывает ошибки

```
сообщение -> разбор JSON и валидация -> usecase (одна транзакция: inbox + создание поездки)
   |                |                           |
   |            ошибка                  ok / duplicate / ошибка
   |                v                           v
   |             в DLQ  <---------------- ошибка -> в DLQ
   |                |
   +-- запись в DLQ удалась -> коммит оффсета -> следующее сообщение
       запись в DLQ не удалась -> оффсет НЕ коммитится, повтор через 1 с
```

- Автокоммит выключен, оффсет коммитится вручную после обработки: гарантия at-least-once.
- Повторная доставка отсекается таблицей `processed_commands` (inbox): проверка `command_id`, создание поездки и
  вставка `command_id` идут в одной транзакции через `TxManager`. Повтор — метрика `result=duplicate`, а не DLQ.
- Ретраев обработки нет (упрощение лабораторной): любая необработанная команда уезжает в DLQ, в том числе из-за
  моргнувшей БД. Единственный повтор — запись в сам DLQ: сообщение терять нельзя.
- Партиции обрабатываются независимо (по горутине на партицию), внутри партиции по порядку; общий потолок
  параллелизма — `CONSUMER_CONCURRENCY`.
- Остановка: по отмене контекста consumer дорабатывает текущее сообщение и коммитит его.
- Сообщения из DLQ разбирает человек: смотрим `dlq.reason`/`dlq.error`, исправляем причину и кладём
  сообщение обратно в `trip.commands.v1`.

### Где может потеряться событие

`TripCompletedEvent` публикуется после коммита транзакции завершения поездки, в той же горутине запроса.
Событие теряется, если:

1. процесс упал между коммитом транзакции и публикацией;
2. брокер недоступен или не ответил за 3 секунды: ошибка логируется уровнем `Error` и считается в
   `tripgo.events.published{result="error"}`, но поездка остаётся завершённой, клиент получает 200;
3. публикация вернула ошибку после того, как брокер всё же записал сообщение (редкий дубль, а не потеря).

Повторов нет. Закрывает проблему transactional outbox из лабораторной работы 5 (вариант A).

### Метрики лабораторной работы 4

`rpc.server.duration`, `rpc.client.duration`, `messaging.publish.duration`, `tripgo.events.published{event_type,result}`,
`tripgo.commands.consumed{result=ok|duplicate|dlq}`, `tripgo.consumer.lag`.

### Трассировка

W3C TraceContext пробрасывается через gRPC-метаданные (серверный и клиентский interceptor) и через заголовки
Kafka-сообщений (`traceparent`): producer открывает спан `publish <topic>` с атрибутом
`messaging.destination.name`, consumer достаёт контекст из заголовков и продолжает трейс спаном `process <topic>`.

## Тесты и линтер

| Команда | Что делает |
|---|---|
| `make test` | unit-тесты с `-race` и покрытием |
| `make test-integration` | интеграционные тесты на реальном PostgreSQL |
| `make lint` | `golangci-lint` с `depguard` и остальными линтерами |
| `make fmt` | форматтеры `gofumpt` и `gci` |
| `go generate ./...` | перегенерация моков |

Для `make test-integration` нужен запущенный PostgreSQL из `tripgoctl environment start` и переменная `DATABASE_URL` из `.env`:

```bash
export $(grep -v '^#' .env | xargs)
make test-integration
```

Каждый интеграционный тест создаёт свои данные с уникальными id и удаляет их после себя, поэтому тесты можно запускать повторно.