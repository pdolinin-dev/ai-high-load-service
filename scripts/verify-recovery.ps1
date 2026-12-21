param([string]$RunName = 'verification-recovery-v1')

$ErrorActionPreference = 'Stop'
$project = 'ai-service-verification'
$manifest = Join-Path $PSScriptRoot '../deploy/compose/verification.yaml'
$evidenceDir = Join-Path $PSScriptRoot "../docs/evidence/$RunName"
New-Item -ItemType Directory -Force -Path $evidenceDir | Out-Null
$created = $false

function Compose {
    docker --context desktop-linux compose -p $project -f $manifest @args
    if ($LASTEXITCODE -ne 0) { throw "Docker Compose failed: $args" }
}

function Status([string]$Path) {
    try { return [int](Invoke-WebRequest -UseBasicParsing -Uri "http://127.0.0.1:18080$Path" -TimeoutSec 3).StatusCode }
    catch {
        if ($_.Exception.Response) { return [int]$_.Exception.Response.StatusCode }
        return 0
    }
}

function AssertStatus([string]$Path, [int]$Expected) {
    $actual = Status $Path
    if ($actual -ne $Expected) { throw "$Path returned $actual, expected $Expected" }
    "PASS: $Path = $actual" | Out-File (Join-Path $evidenceDir 'recovery.log') -Append -Encoding utf8
    Write-Output "PASS: $Path = $actual"
}

function WaitStatus([string]$Path, [int]$Expected) {
    for ($attempt = 0; $attempt -lt 40; $attempt++) {
        if ((Status $Path) -eq $Expected) { return }
        Start-Sleep -Milliseconds 500
    }
    throw "Timed out waiting for $Path = $Expected"
}

# Отдельный проект не должен содержать чужие или ранее запущенные контейнеры.
$existing = @(Compose ps -aq)
if ($existing.Count -gt 0) { throw 'Verification project already exists; inspect it before running this script.' }
try {
    $created = $true
    Compose create
    Compose up -d --no-deps service
    WaitStatus '/healthz' 200
    # Ждём дольше прежнего пятисекундного таймаута подключения.
    Start-Sleep -Seconds 7
    AssertStatus '/healthz' 200
    AssertStatus '/readyz' 503
    Compose start redis
    WaitStatus '/readyz' 200
    AssertStatus '/readyz' 200

    # Все тесты выполняются с настоящим изолированным Redis, включая интеграционный.
    $savedAddress = $env:REDIS_TEST_ADDRESS
    $savedPassword = $env:REDIS_TEST_PASSWORD
    try {
        $env:REDIS_TEST_ADDRESS = '127.0.0.1:16379'
        $env:REDIS_TEST_PASSWORD = ''
        go test -race -count=1 -cover -v ./... 2>&1 |
            Tee-Object -Variable testOutput
        $testExit = $LASTEXITCODE
        $testOutput | Out-File (Join-Path $evidenceDir 'go-tests.log') -Encoding utf8
        if ($testExit -ne 0) { throw 'Go tests failed.' }
    } finally {
        $env:REDIS_TEST_ADDRESS = $savedAddress
        $env:REDIS_TEST_PASSWORD = $savedPassword
    }

    Compose stop redis
    AssertStatus '/healthz' 200
    AssertStatus '/readyz' 503
    Compose start redis
    WaitStatus '/readyz' 200
    $payload = @{ device_id='recovery-probe'; timestamp=[DateTime]::UtcNow.ToString('o'); cpu=42; rps=500 } | ConvertTo-Json
    $result = Invoke-RestMethod -Uri 'http://127.0.0.1:18080/api/v1/metrics' -Method Post -ContentType 'application/json' -Body $payload
    if ($result.device_id -ne 'recovery-probe') { throw 'Unexpected HTTP response after recovery.' }
    $container = Compose ps -q service
    $restarts = docker --context desktop-linux inspect --format '{{.RestartCount}}' $container
    if ($LASTEXITCODE -ne 0 -or [int]$restarts -ne 0) { throw 'Application restarted during recovery verification.' }
    "PASS: HTTP ingestion recovered; application restarts=$restarts" |
        Out-File (Join-Path $evidenceDir 'recovery.log') -Append -Encoding utf8
    Write-Output "PASS: HTTP ingestion recovered; application restarts=$restarts"
} finally {
    if ($created) {
        Compose logs --no-color | Out-File (Join-Path $evidenceDir 'containers.log') -Encoding utf8
        # Удаляем только контейнеры и сеть созданного этим тестом отдельного проекта.
        Compose down
    }
}
