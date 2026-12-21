param(
    [Parameter(Mandatory=$true)][ValidatePattern('^[a-z0-9-]+$')][string[]]$Runs,
    [ValidatePattern('^[a-z0-9-]+$')][string]$OutputName = 'cache-ab-combined'
)

$ErrorActionPreference = 'Stop'
$root = Join-Path $PSScriptRoot '../docs/evidence'
$trials = @()
$series = @()
foreach ($run in $Runs) {
    $result = Get-Content -Raw -Encoding utf8 (Join-Path $root "$run/comparison.json") | ConvertFrom-Json
    $series += $result
    $trials += $result.trials
}
if (@($series.users | Select-Object -Unique).Count -ne 1 -or
    @($series.replicas | Select-Object -Unique).Count -ne 1) {
    throw 'The runs use different loads or replica counts.'
}
if (@($trials | Where-Object { $_.failures -ne 0 -or $_.requests -le 0 }).Count -gt 0) {
    throw 'Cannot aggregate failed or empty trials.'
}

function Mean($Group, [string]$Value, [string]$Weight) {
    $sum=0.0; $count=0.0
    foreach($row in $Group) { $sum += $row.$Value * $row.$Weight; $count += $row.$Weight }
    if ($count -le 0) { throw 'Empty measurement group.' }
    return $sum/$count
}

$cached = @($trials | Where-Object mode -eq 'cache')
$recomputed = @($trials | Where-Object mode -eq 'recompute')
$cacheMean = Mean $cached 'average_ms' 'requests'
$recomputeMean = Mean $recomputed 'average_ms' 'requests'
$serverCache = Mean $cached 'server_average_ms' 'server_count'
$serverRecompute = Mean $recomputed 'server_average_ms' 'server_count'
$worstCache = ($cached | Measure-Object average_ms -Maximum).Maximum
$bestRecompute = ($recomputed | Measure-Object average_ms -Minimum).Minimum
$output = @{
    source_runs=$Runs; target_rps=$series[0].target_rps; replicas=$series[0].replicas;
    cached_trials=$cached.Count; recomputed_trials=$recomputed.Count;
    client_cached_average_ms=$cacheMean; client_recomputed_average_ms=$recomputeMean;
    client_improvement_percent=(1-$cacheMean/$recomputeMean)*100;
    client_average_goal_20_percent=((1-$cacheMean/$recomputeMean) -ge 0.20);
    worst_cached_trial_ms=$worstCache; best_recomputed_trial_ms=$bestRecompute;
    all_cached_trials_20_percent_faster_than_all_recomputed_trials=($worstCache -le 0.8*$bestRecompute);
    server_cached_average_ms=$serverCache; server_recomputed_average_ms=$serverRecompute;
    server_improvement_percent=(1-$serverCache/$serverRecompute)*100;
    trials=$trials
}
$directory = Join-Path $root $OutputName
New-Item -ItemType Directory -Force -Path $directory | Out-Null
$output | ConvertTo-Json -Depth 20 | Out-File (Join-Path $directory 'comparison.json') -Encoding utf8
$output.Remove('trials')
$output | ConvertTo-Json
