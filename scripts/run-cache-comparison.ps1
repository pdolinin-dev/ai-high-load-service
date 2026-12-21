param(
    [ValidatePattern('^[a-z0-9-]{1,35}$')][string]$RunName = 'cache-ab-v1',
    [ValidateRange(1, 1000)][int]$Users = 100,
    [string]$Duration = '70s'
)

$ErrorActionPreference = 'Stop'
$evidenceDir = Join-Path $PSScriptRoot "../docs/evidence/$RunName"
if (Test-Path -LiteralPath $evidenceDir) { throw 'Choose a new RunName to preserve existing evidence.' }
New-Item -ItemType Directory -Path $evidenceDir | Out-Null
$prefix = 'cab-' + [guid]::NewGuid().ToString('N').Substring(0, 12)
$target = 'http://ingress-nginx-controller.ingress-nginx.svc.cluster.local'
$manifest = Join-Path $PSScriptRoot '../deploy/k8s/loadtest/job.yaml'
$records = @()

function Kube {
    $result = kubectl @args
    if ($LASTEXITCODE -ne 0) { throw "kubectl failed: $args" }
    return $result
}

function SaveJson($Value, [string]$Path) {
    $Value | ConvertTo-Json -Depth 30 | Out-File -LiteralPath $Path -Encoding utf8
}

function StartJob([string]$Name, [string]$Mode) {
    $job = (Kube create --dry-run=client -f $manifest -o json) | ConvertFrom-Json
    $job.metadata.name = $Name
    $container = $job.spec.template.spec.containers[0]
    $container.env = @(
        @{name='CACHE_BENCH_HOST';value=$target},
        @{name='CACHE_BENCH_PREFIX';value=$prefix},
        @{name='CACHE_BENCH_MODE';value=$Mode}
    )
    $job.spec.template.spec.volumes[0].configMap.name = 'cache-ab-scripts'
    if ($Mode -eq 'seed') {
        $container | Add-Member -NotePropertyName command -NotePropertyValue @('python')
        $container.args = @('/mnt/locust/cache_seed.py')
    } else {
        $container.args = @('-f','/mnt/locust/cache_compare.py','--headless',
            '--processes','4','--reset-stats','--stop-timeout','10',
            '-u',"$Users",'-r','25','-t',$Duration,'--host',$target,'--only-summary')
    }
    $job | ConvertTo-Json -Depth 30 | kubectl apply -f -
    if ($LASTEXITCODE -ne 0) { throw "Unable to create $Name" }
    $deadline = (Get-Date).AddMinutes(15)
    do {
        $state = (Kube get job $Name -n ai-high-load -o json) | ConvertFrom-Json
        if ($state.status.failed -gt 0) {
            Kube logs "job/$Name" -n ai-high-load | Out-File (Join-Path $evidenceDir "$Name-failed.log") -Encoding utf8
            throw "Job $Name failed; inspect saved log."
        }
        if ($state.status.succeeded -gt 0) { return }
        Start-Sleep -Seconds 5
    } while ((Get-Date) -lt $deadline)
    throw "Timed out waiting for $Name"
}

function ReadCounters([string]$Directory, [string]$Stage) {
    $counters = @{cache_sum=0.0;cache_count=0.0;recompute_sum=0.0;recompute_count=0.0}
    $pods = (Kube get pods -n ai-high-load -l app.kubernetes.io/name=cache-ab-service -o json) | ConvertFrom-Json
    if ($pods.items.Count -ne 2) { throw 'Expected exactly two benchmark replicas.' }
    foreach ($pod in $pods.items) {
        if ($pod.status.containerStatuses[0].restartCount -ne 0) { throw 'Benchmark pod restarted.' }
        $name = $pod.metadata.name
        $metrics = Kube get --raw "/api/v1/namespaces/ai-high-load/pods/${name}:8080/proxy/metrics" --request-timeout=15s
        $metrics | Out-File (Join-Path $Directory "$Stage-$name.prom") -Encoding utf8
        foreach ($line in $metrics) {
            if ($line -match '^analysis_read_duration_seconds_(sum|count)\{mode="(cache|recompute)"\} ([0-9.eE+-]+)$') {
                $key = $Matches[2] + '_' + $Matches[1]
                $counters[$key] += [double]::Parse($Matches[3], [cultureinfo]::InvariantCulture)
            }
        }
    }
    return $counters
}

Kube rollout status deployment/cache-ab-service -n ai-high-load --timeout=120s
Kube get deployment cache-ab-service -n ai-high-load -o yaml |
    Out-File (Join-Path $evidenceDir 'deployment.yaml') -Encoding utf8
Write-Output "Seeding frozen fixtures: $prefix"
StartJob "$RunName-seed" 'seed'
Kube logs "job/$RunName-seed" -n ai-high-load |
    Out-File (Join-Path $evidenceDir 'seed.log') -Encoding utf8

# Порядок ABBA уменьшает влияние прогрева и постепенного изменения фоновой нагрузки.
$modes = @('cache','recompute','recompute','cache')
for ($index=0; $index -lt $modes.Count; $index++) {
    $mode = $modes[$index]
    $name = "$RunName-$($index+1)-$mode"
    $phaseDir = Join-Path $evidenceDir "$($index+1)-$mode"
    New-Item -ItemType Directory -Path $phaseDir | Out-Null
    $before = ReadCounters $phaseDir 'before'
    Write-Output "Starting phase $($index+1)/4: $mode"
    StartJob $name $mode
    $after = ReadCounters $phaseDir 'after'
    $log = Kube logs "job/$name" -n ai-high-load
    $log | Out-File (Join-Path $phaseDir 'locust.log') -Encoding utf8
    $line = $log | Where-Object { $_ -like 'RESULT_JSON=*' } | Select-Object -Last 1
    if (-not $line) { throw 'No RESULT_JSON in the Locust log.' }
    $summary = $line.Substring('RESULT_JSON='.Length) | ConvertFrom-Json
    $count = $after["${mode}_count"] - $before["${mode}_count"]
    $sum = $after["${mode}_sum"] - $before["${mode}_sum"]
    if ($count -le 0 -or $summary.requests -le 0 -or $summary.failures -gt 0) { throw 'Invalid measurement or HTTP failures.' }
    $summary | Add-Member -NotePropertyName server_count -NotePropertyValue $count
    $summary | Add-Member -NotePropertyName server_sum_seconds -NotePropertyValue $sum
    $summary | Add-Member -NotePropertyName server_average_ms -NotePropertyValue ($sum/$count*1000)
    SaveJson $summary (Join-Path $phaseDir 'summary.json')
    $records += $summary
    Write-Output "Completed $mode : RPS=$($summary.rps), average=$($summary.average_ms), p95=$($summary.p95_ms), server=$($summary.server_average_ms) ms"
}

function WeightedMean($Group, [string]$Value, [string]$Weight) {
    $total = 0.0
    $weightSum = 0.0
    foreach ($record in $Group) { $total += $record.$Value * $record.$Weight; $weightSum += $record.$Weight }
    return $total/$weightSum
}
$cached = @($records | Where-Object mode -eq 'cache')
$recomputed = @($records | Where-Object mode -eq 'recompute')
$cacheMean = WeightedMean $cached 'average_ms' 'requests'
$recomputeMean = WeightedMean $recomputed 'average_ms' 'requests'
$serverCache = WeightedMean $cached 'server_average_ms' 'server_count'
$serverRecompute = WeightedMean $recomputed 'server_average_ms' 'server_count'
$comparison = @{
    fixture_prefix=$prefix; order=$modes; users=$Users; target_rps=($Users*5); replicas=2;
    client_cached_average_ms=$cacheMean; client_recomputed_average_ms=$recomputeMean;
    client_improvement_percent=(1-$cacheMean/$recomputeMean)*100;
    client_goal_20_percent=((1-$cacheMean/$recomputeMean) -ge 0.20);
    server_cached_average_ms=$serverCache; server_recomputed_average_ms=$serverRecompute;
    server_improvement_percent=(1-$serverCache/$serverRecompute)*100;
    trials=$records
}
SaveJson $comparison (Join-Path $evidenceDir 'comparison.json')
$comparison | ConvertTo-Json -Depth 5
