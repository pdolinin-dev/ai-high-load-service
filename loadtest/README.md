# Нагрузочное тестирование

Сценарий использует `FastHttpUser`: 200 виртуальных устройств с ограничением
5 запросов в секунду на пользователя формируют целевую нагрузку около 1000 RPS.
Каждое сотое событие после заполнения окна получает искусственный выброс.

Smoke-тест на 30 секунд:

```powershell
docker run --rm `
  --add-host host.docker.internal:host-gateway `
  -e TARGET_HOST_HEADER=ai-service.local `
  -v "${PWD}/loadtest:/mnt/locust" `
  -w /mnt/locust `
  locustio/locust:latest `
  -f locustfile.py --headless -u 20 -r 10 -t 30s `
  --host http://host.docker.internal:8081
```

Основной тест на 5 минут:

```powershell
docker run --rm `
  --add-host host.docker.internal:host-gateway `
  -e TARGET_HOST_HEADER=ai-service.local `
  -v "${PWD}/loadtest:/mnt/locust" `
  -w /mnt/locust `
  locustio/locust:latest `
  -f locustfile.py --headless -u 200 -r 20 -t 5m `
  --host http://host.docker.internal:8081 `
  --csv results/load-1000rps --html results/load-1000rps.html
```
