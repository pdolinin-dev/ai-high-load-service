param([string]$RunName = 'ingress-compact')

$ErrorActionPreference = 'Stop'
$evidenceDir = Join-Path $PSScriptRoot "../docs/evidence/$RunName"
New-Item -ItemType Directory -Force -Path $evidenceDir | Out-Null
$proxy = '/api/v1/namespaces/monitoring/services/monitoring-kube-prometheus-prometheus:9090/proxy'

# API Kubernetes проксирует запросы к Prometheus без фонового port-forward.
foreach ($endpoint in @('alerts', 'rules', 'targets')) {
    kubectl get --raw "$proxy/api/v1/$endpoint" --request-timeout=15s |
        Out-File (Join-Path $evidenceDir "$endpoint.json") -Encoding utf8
}

$queries = @{
    ingest_rps = 'sum(rate(metrics_ingested_total[1m]))'
    http_p95 = 'histogram_quantile(0.95,sum by(le)(rate(http_request_duration_seconds_bucket{route="/api/v1/metrics"}[1m])))'
    anomalies_per_minute = 'sum(increase(anomalies_total[1m]))'
    cpu_by_pod = 'sum by(pod)(rate(process_cpu_seconds_total{namespace="ai-high-load"}[1m]))'
    queue_depth = 'sum(analytics_queue_depth)'
    replicas = 'kube_deployment_status_replicas_available{namespace="ai-high-load",deployment="ai-high-load-service"}'
    ingress_cpu = 'sum(rate(container_cpu_usage_seconds_total{namespace="ingress-nginx",container="controller"}[1m]))'
    ingress_throttling = 'sum(rate(container_cpu_cfs_throttled_periods_total{namespace="ingress-nginx",container="controller"}[1m]))/clamp_min(sum(rate(container_cpu_cfs_periods_total{namespace="ingress-nginx",container="controller"}[1m])),0.001)'
    service_throttling = 'sum by(pod)(rate(container_cpu_cfs_throttled_periods_total{namespace="ai-high-load",container="service"}[1m]))/sum by(pod)(rate(container_cpu_cfs_periods_total{namespace="ai-high-load",container="service"}[1m]))'
}

foreach ($entry in $queries.GetEnumerator()) {
    $encoded = [uri]::EscapeDataString($entry.Value)
    kubectl get --raw "$proxy/api/v1/query?query=$encoded" --request-timeout=15s |
        Out-File (Join-Path $evidenceDir "$($entry.Key).json") -Encoding utf8
}
kubectl top pods -n ai-high-load --request-timeout=10s |
    Out-File (Join-Path $evidenceDir 'cpu-memory.txt') -Encoding utf8
kubectl get hpa -n ai-high-load --request-timeout=10s |
    Out-File (Join-Path $evidenceDir 'hpa-live.txt') -Encoding utf8
