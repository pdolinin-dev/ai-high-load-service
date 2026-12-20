# Нагрузочное тестирование

Сценарий использует `FastHttpUser`: 200 виртуальных устройств с ограничением
5 запросов в секунду на пользователя формируют целевую нагрузку около 1000 RPS.
Каждое сотое событие после заполнения окна получает искусственный выброс.

Smoke-тест на 30 секунд:

```powershell
docker --context desktop-linux run --rm `
  --add-host host.docker.internal:host-gateway `
  -e TARGET_HOST_HEADER=ai-service.local `
  -v "${PWD}/loadtest:/mnt/locust" `
  -w /mnt/locust `
  locustio/locust:2.48.0 `
  -f locustfile.py --headless -u 20 -r 10 -t 30s `
  --host http://host.docker.internal:8081
```

Основной тест на 5 минут:

```powershell
docker --context desktop-linux run --rm `
  --add-host host.docker.internal:host-gateway `
  -e TARGET_HOST_HEADER=ai-service.local `
  -v "${PWD}/loadtest:/mnt/locust" `
  -w /mnt/locust `
  locustio/locust:2.48.0 `
  -f locustfile.py --headless -u 200 -r 20 -t 5m `
  --host http://host.docker.internal:8081 `
  --csv results/load-1000rps --html results/load-1000rps.html
```

Для основного теста рекомендуется Kubernetes Job из
`deploy/k8s/loadtest/job.yaml`: он использует два процесса генератора и проходит
через Ingress без дополнительного сетевого перехода через Windows.
Внешний путь через `localhost:8081` проверяется отдельно коротким тестом.
Locust 2.48.0 в данной среде выдавал ошибку CSV writer при завершении;
Kubernetes Job сохраняет итог в логах и строке `RESULT_JSON`.
