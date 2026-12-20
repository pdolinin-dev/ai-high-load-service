# Locust Job в Kubernetes

ConfigMap создаётся из единственного исходного сценария, чтобы не хранить копию
`locustfile.py` внутри YAML:

```powershell
kubectl create configmap locust-script `
  --namespace ai-high-load `
  --from-file=locustfile.py=loadtest/locustfile.py `
  --dry-run=client -o yaml | kubectl apply -f -

kubectl apply -f deploy/k8s/loadtest/job.yaml
kubectl wait --for=condition=complete job/locust-1000-rps-v3 `
  --namespace ai-high-load --timeout=10m
kubectl logs job/locust-1000-rps-v3 --namespace ai-high-load
```

Перед повторным запуском удаляется только завершённый Job:

```powershell
kubectl delete job locust-1000-rps-v3 --namespace ai-high-load
```

Основной Job использует два процесса Locust и направляет запросы через
внутрикластерный Service Ingress NGINX с заголовком `Host: ai-service.local`.
250 пользователей по 5 запросов в секунду задают до 1250 RPS. Фактическая
скорость берётся из итоговой статистики, а не из числа пользователей.
Статистика сбрасывается после набора пользователей; общий запуск длится 5 минут
20 секунд, чтобы после разгона осталось не менее пяти минут измерений.

Вместо CSV writer в Locust 2.48.0 используется JSON в stdout: в этой среде
CSV writer завершался с ошибкой при остановке. Логи и HPA сохраняются командой:

```powershell
./scripts/collect-evidence.ps1 -RunName ingress-limit2cpu -JobName locust-1000-rps-v3
./scripts/check-load-result.ps1 -SummaryPath docs/evidence/ingress-limit2cpu/summary.json
```
