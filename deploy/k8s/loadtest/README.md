# Locust Job в Kubernetes

ConfigMap создаётся из единственного исходного сценария, чтобы не хранить копию
`locustfile.py` внутри YAML:

```powershell
kubectl create configmap locust-script `
  --namespace ai-high-load `
  --from-file=locustfile.py=loadtest/locustfile.py `
  --dry-run=client -o yaml | kubectl apply -f -

kubectl apply -f deploy/k8s/loadtest/job.yaml
kubectl wait --for=condition=complete job/locust-1000-rps `
  --namespace ai-high-load --timeout=10m
kubectl logs job/locust-1000-rps --namespace ai-high-load
```

Перед повторным запуском удаляется только завершённый Job:

```powershell
kubectl delete job locust-1000-rps --namespace ai-high-load
```
