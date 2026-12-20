# AI High Load Service

Учебный высоконагруженный сервис на Go принимает поток метрик CPU/RPS,
вычисляет скользящее среднее по окну из 50 событий и ищет аномалии по
правилу `|z-score| > 2`. Общее окно и последний результат хранятся в Redis,
поэтому несколько реплик сервиса используют одинаковую историю.

## Возможности

- HTTP API для приёма метрик и чтения последнего результата;
- bounded channel и пул worker goroutines;
- rolling average и z-score на чистом Go;
- атомарное Redis-окно через Lua-скрипт;
- Prometheus-метрики RPS, latency, ошибок, аномалий, очереди и кэша;
- health/readiness endpoints;
- контейнер без root на базе `scratch`;
- unit-тесты, race detector и синтетическая проверка качества.

## HTTP API

### Приём метрики

```http
POST /api/v1/metrics
Content-Type: application/json

{
  "device_id": "sensor-42",
  "timestamp": "2026-12-20T12:00:00Z",
  "cpu": 72.4,
  "rps": 1040
}
```

### Остальные маршруты

- `GET /api/v1/analyze/{device_id}` — последний результат из Redis;
- `GET /healthz` — проверка процесса;
- `GET /readyz` — проверка соединения с Redis;
- `GET /metrics` — метрики Prometheus.

## Локальный запуск

Требуются Go 1.26+, Docker и Docker Compose. Исходное задание допускает Go 1.22+,
но выбранные версии зависимостей требуют Go 1.26.

```powershell
$env:Path += ";C:\Users\pavel\sdk\go1.26.1\bin"
go test -race -cover ./...
docker compose up --build -d
curl.exe http://localhost:8080/healthz
```

Остановка окружения:

```powershell
docker compose down
```

## Настройки

| Переменная | Значение по умолчанию | Назначение |
|---|---:|---|
| `HTTP_ADDRESS` | `:8080` | Адрес HTTP-сервера |
| `REDIS_ADDRESS` | `localhost:6379` | Адрес Redis |
| `REDIS_PASSWORD` | пусто | Пароль Redis |
| `REDIS_DATABASE` | `0` | Номер базы Redis |
| `ANALYTICS_WINDOW_SIZE` | `50` | Размер скользящего окна |
| `ANALYTICS_ZSCORE_THRESHOLD` | `2` | Порог аномалии |
| `ANALYTICS_WORKERS` | `2 × GOMAXPROCS` | Количество worker goroutines |
| `ANALYTICS_QUEUE_SIZE` | `4096` | Размер входной очереди |
| `REDIS_HISTORY_TTL` | `1h` | Время хранения истории |
| `REDIS_CACHE_TTL` | `5m` | Время хранения последнего результата |
