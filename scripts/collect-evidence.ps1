param(
    [string]$RunName = 'baseline-single-process',
    [string]$JobName = 'locust-1000-rps',
    [double]$MinimumRps = 1000
)

$ErrorActionPreference = 'Stop'
$evidenceDir = Join-Path $PSScriptRoot "../docs/evidence/$RunName"
New-Item -ItemType Directory -Force -Path $evidenceDir | Out-Null

# Сохраняются фактические ответы Kubernetes и логи, а не пересказ результатов.
kubectl logs "job/$JobName" -n ai-high-load --request-timeout=10s 2>&1 |
    Out-File (Join-Path $evidenceDir 'locust.log') -Encoding utf8

# Машиночитаемый итог берётся из фактической статистики главного процесса Locust.
$summaryLine = Get-Content (Join-Path $evidenceDir 'locust.log') -Encoding utf8 |
    Where-Object { $_ -like 'RESULT_JSON=*' } | Select-Object -Last 1
if ($summaryLine) {
    $summary = $summaryLine.Substring('RESULT_JSON='.Length) | ConvertFrom-Json
    # Порог зависит от сценария: 500 RPS проверяются отдельно от 1000 RPS.
    $summary | Add-Member -NotePropertyName required_rps -NotePropertyValue $MinimumRps -Force
    $summary | Add-Member -NotePropertyName throughput_pass -NotePropertyValue ($summary.rps -ge $MinimumRps) -Force
    # В задании latency < 50 мс задан без перцентиля: проверяем среднее,
    # а добровольную цель p95 < 50 мс сохраняем отдельным показателем.
    $summary | Add-Member -NotePropertyName latency_pass -NotePropertyValue ($summary.average_ms -lt 50) -Force
    $summary | Add-Member -NotePropertyName p95_goal_pass -NotePropertyValue ($summary.p95_ms -lt 50) -Force
    $summary | Add-Member -NotePropertyName latency_criterion -NotePropertyValue 'average_ms < 50; percentile unspecified in assignment' -Force
    $summary | ConvertTo-Json | Out-File (Join-Path $evidenceDir 'summary.json') -Encoding utf8
    $summary | Format-List
}
kubectl get pods,hpa,svc,ingress -n ai-high-load -o wide --request-timeout=10s 2>&1 |
    Out-File (Join-Path $evidenceDir 'resources.txt') -Encoding utf8
kubectl describe hpa ai-high-load-service -n ai-high-load --request-timeout=10s 2>&1 |
    Out-File (Join-Path $evidenceDir 'hpa.txt') -Encoding utf8
kubectl get events -n ai-high-load --sort-by=.lastTimestamp --request-timeout=10s 2>&1 |
    Out-File (Join-Path $evidenceDir 'events.txt') -Encoding utf8
Write-Output "Материалы сохранены: $evidenceDir"
