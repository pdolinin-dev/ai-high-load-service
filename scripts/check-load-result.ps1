param(
    [Parameter(Mandatory = $true)][string]$SummaryPath,
    [double]$MinimumRps = 1000,
    [switch]$RequireP95
)

$ErrorActionPreference = 'Stop'
$result = Get-Content -Raw -Encoding utf8 -LiteralPath $SummaryPath | ConvertFrom-Json

# Проверяется измеренный результат, включая длительность после сброса статистики.
if ($result.requests -le 0 -or $result.duration_seconds -lt 300) {
    throw 'Insufficient measurement duration or no requests.'
}
if ($result.rps -lt $MinimumRps) {
    throw "Throughput requirement failed: $($result.rps) RPS."
}
if ($RequireP95 -and ($null -eq $result.p95_ms -or $result.p95_ms -ge 50)) {
    throw "Strict latency goal failed: p95=$($result.p95_ms) ms."
}
if ($null -eq $result.average_ms -or $result.average_ms -ge 50) {
    throw "Latency requirement failed: average=$($result.average_ms) ms."
}
if (($result.failures / $result.requests) -gt 0.01) {
    throw "Reliability requirement failed: $($result.failures) failures."
}
Write-Output "PASS: $($result.rps) RPS, average=$($result.average_ms) ms, p95=$($result.p95_ms) ms, failures=$($result.failures), duration=$($result.duration_seconds) s."
