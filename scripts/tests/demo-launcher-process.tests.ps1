# Real Windows process ownership proof; no application, database or network calls.
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot '..\demo\Start-CustomerDemo.ps1') -FunctionsOnly

$fixtureRoot = Join-Path $root ('tmp\demo-process-proof-' + [guid]::NewGuid().ToString('N'))
$runsPath = Join-Path $fixtureRoot 'runs'
[void](New-Item -ItemType Directory -Path $runsPath -Force)
$script:proofRuns = New-Object System.Collections.ArrayList
$originalHttpAddress = $env:KAPSORA_HTTP_ADDR
$env:KAPSORA_HTTP_ADDR = ':18090'

function Import-DotEnv {}
function Get-NativeProbe {
    [pscustomobject]@{ PostgreSQL = $true; MinIO = $true; Clamd = $true; Mailpit = $true }
}
function Get-DemoListeners { @() }
function Test-AppReady { $false }
function Get-AppProbe {
    [pscustomobject]@{ API = $false; Admin = $false; Provider = $false; Member = $false }
}
function Get-AppStartupDeadline { [datetime]::UtcNow.AddSeconds(-1) }

function New-ProofRun([string]$name) {
    $runPath = Join-Path $runsPath $name
    [void](New-Item -ItemType Directory -Path $runPath -Force)
    $supervisorScript = Join-Path $runPath 'supervisor.ps1'
    @'
$deadline = [datetime]::UtcNow.AddSeconds(60)
while (-not (Test-Path -LiteralPath (Join-Path $PSScriptRoot 'stop.signal')) -and [datetime]::UtcNow -lt $deadline) {
    Start-Sleep -Milliseconds 50
}
'@ | Set-Content -LiteralPath $supervisorScript -Encoding Ascii
    $jobName = 'Local\KapsoraDev-' + [guid]::NewGuid().ToString('N')
    $job = [KapsoraDevJob]::Create($jobName)
    $record = [pscustomobject]@{ RunPath = $runPath; Job = $job; Supervisor = $null; Child = $null }
    [void]$script:proofRuns.Add($record)
    $record.Supervisor = Start-Process powershell.exe -WindowStyle Hidden -PassThru -ArgumentList @('-NoProfile', '-File', ('"' + $supervisorScript + '"'))
    [void]$record.Supervisor.Handle
    $record.Child = Start-Process powershell.exe -WindowStyle Hidden -PassThru -ArgumentList @('-NoProfile', '-Command', 'Start-Sleep -Seconds 60')
    [void]$record.Child.Handle
    [KapsoraDevJob]::Assign($job, $record.Child.Id, $record.Child.StartTime.ToUniversalTime().Ticks)
    $state = @{ JobName = $jobName; Supervisor = @{ Id = $record.Supervisor.Id; Created = $record.Supervisor.StartTime.ToUniversalTime().Ticks } }
    [IO.File]::WriteAllText((Join-Path $runPath 'state.json'), ($state | ConvertTo-Json -Compress))
    return $record
}

function Start-DemoHelper([string]$scriptPath, [string]$label, [string[]]$helperArgs = @()) {
    if ($label -ne 'dev-up') { throw 'Unexpected native helper invocation in isolated proof.' }
    $script:ownProof = New-ProofRun 'new-app'
    # Simulate another workspace run appearing concurrently. Its identity differs.
    $script:otherProof = New-ProofRun 'other-app'
    $childTicks = $ownProof.Child.StartTime.ToUniversalTime().Ticks
    if (-not [KapsoraDevJob]::Contains($ownProof.Job, $ownProof.Child.Id, $childTicks)) {
        throw 'Own child was not recognized as a job member.'
    }
    if ([KapsoraDevJob]::Contains($ownProof.Job, $ownProof.Child.Id, ($childTicks - 1))) {
        throw 'Stale process creation identity was accepted.'
    }
    if ([KapsoraDevJob]::Contains($ownProof.Job, $otherProof.Child.Id, $otherProof.Child.StartTime.ToUniversalTime().Ticks)) {
        throw 'Another job child was recognized as this job member.'
    }
    if ([KapsoraDevJob]::Contains($ownProof.Job, $ownProof.Supervisor.Id, $ownProof.Supervisor.StartTime.ToUniversalTime().Ticks)) {
        throw 'Supervisor outside the job was recognized as a member.'
    }
    $validated = @(Get-ValidatedOwnedRuns)
    try {
        if ($validated.Count -ne 2) { throw 'Both synthetic run manifests must validate.' }
        $onlyOwn = @($validated | Where-Object { $_.Supervisor.Id -eq $ownProof.Supervisor.Id })
        if (-not (Test-DemoListenerOwned ([pscustomobject]@{ OwningProcess = $ownProof.Child.Id }) $onlyOwn)) {
            throw 'Actual owned child failed the listener ownership wrapper.'
        }
        if (Test-DemoListenerOwned ([pscustomobject]@{ OwningProcess = $otherProof.Child.Id }) $onlyOwn) {
            throw 'Other run child passed the listener ownership wrapper.'
        }
        if (Test-DemoListenerOwned ([pscustomobject]@{ OwningProcess = [int]::MaxValue }) $onlyOwn) {
            throw 'Missing process passed the listener ownership wrapper.'
        }
    } finally { Close-ValidatedRuns $validated }
    [pscustomobject]@{ Process = $script:ownProof.Supervisor; OutLog = 'proof.out'; ErrLog = 'proof.err' }
}

try {
    $failure = $null
    try { Invoke-DemoStart } catch { $failure = $_.Exception.Message }
    if ($failure -notlike '*newly started app run was stopped*') { throw "Expected bounded timeout cleanup: $failure" }
    if (-not $ownProof.Supervisor.WaitForExit(5000)) { throw 'Fresh supervisor survived timeout cleanup.' }
    if (-not $ownProof.Child.WaitForExit(5000)) { throw 'Fresh owned child survived timeout cleanup.' }
    $otherProof.Supervisor.Refresh()
    $otherProof.Child.Refresh()
    if ($otherProof.Supervisor.HasExited -or $otherProof.Child.HasExited) { throw 'Another run was terminated.' }
    if (Test-Path -LiteralPath (Join-Path $otherProof.RunPath 'stop.signal')) { throw 'Another run was signaled.' }
    Write-Host 'demo-launcher real process isolation: PASS (fresh supervisor and child stopped; other run untouched)'
} finally {
    $env:KAPSORA_HTTP_ADDR = $originalHttpAddress
    foreach ($record in $script:proofRuns) {
        if ($record.Job -ne [IntPtr]::Zero) {
            try { [void][KapsoraDevJob]::Terminate($record.Job) } finally { [KapsoraDevJob]::Close($record.Job) }
        }
        foreach ($process in @($record.Supervisor, $record.Child)) {
            if ($null -eq $process) { continue }
            try { if (-not $process.HasExited) { $process.Kill(); [void]$process.WaitForExit(5000) } }
            finally { $process.Dispose() }
        }
    }
    # The only recursive deletion is this test's unique, resolved workspace fixture.
    $resolvedFixture = (Resolve-Path -LiteralPath $fixtureRoot).Path
    $expectedParent = (Resolve-Path -LiteralPath (Join-Path $root 'tmp')).Path + [IO.Path]::DirectorySeparatorChar
    if (-not $resolvedFixture.StartsWith($expectedParent, [StringComparison]::OrdinalIgnoreCase)) {
        throw 'Refusing to remove a fixture outside workspace tmp.'
    }
    Remove-Item -LiteralPath $resolvedFixture -Recurse -Force
}
