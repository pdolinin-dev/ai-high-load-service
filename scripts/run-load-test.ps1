param(
    [Parameter(Mandatory = $true)][string]$Name,
    [ValidateRange(1, 2000)][int]$Users = 210,
    [string]$Duration = '5m20s',
    [int]$Processes = 2,
    [string]$HostHeader = 'ai-service.local'
)

$ErrorActionPreference = 'Stop'
$manifest = Join-Path $PSScriptRoot '../deploy/k8s/loadtest/job.yaml'
$jobJson = kubectl create --dry-run=client -f $manifest -o json
if ($LASTEXITCODE -ne 0) { throw 'Unable to render the Job.' }
$job = $jobJson | ConvertFrom-Json
$job.metadata.name = $Name
$job.spec.template.spec.containers[0].env = @(@{name='TARGET_HOST_HEADER'; value=$HostHeader})

# Для каждого прогона создаётся новый Job; прежние результаты сохраняются.
$job.spec.template.spec.containers[0].args = @(
    '-f', '/mnt/locust/locustfile.py', '--headless',
    '--processes', "$Processes", '--reset-stats',
    # Даём запросам завершиться, чтобы остановка теста не порождала отмены HTTP 499.
    '--stop-timeout', '10',
    '-u', "$Users", '-r', '25', '-t', $Duration,
    '--host', 'http://ingress-nginx-controller.ingress-nginx.svc.cluster.local',
    '--only-summary'
)
$job | ConvertTo-Json -Depth 30 | kubectl apply -f -
if ($LASTEXITCODE -ne 0) { throw 'Unable to create the Job.' }
