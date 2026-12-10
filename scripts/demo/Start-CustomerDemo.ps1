param([switch]$NoOpen, [switch]$FunctionsOnly)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$runsPath = Join-Path $root 'tools\dev-runs'
$logDir = Join-Path $root 'tools\run'
$door = 'http://127.0.0.1:5181/'
$apiHealth = $null
$appPorts = @(5181, 5182, 5183)

. (Join-Path $root 'scripts\dev-processes.ps1')
. (Join-Path $root 'scripts\native\_common.ps1')

function Set-DemoAppEndpoints {
    # dev-up.ps1 uses this setting, with :8080 as its default. Resolve wildcard
    # bind addresses to loopback for the health request.
    $addr = Get-EnvOrDefault 'KAPSORA_HTTP_ADDR' ':8080'
    if (-not ($addr -cmatch '^(?<host>\[[0-9a-fA-F:]+\]|[^:/\s@?#\\]*)\:(?<port>\d{1,5})$')) {
        throw 'Invalid KAPSORA_HTTP_ADDR: expected host:port or :port.'
    }
    $port = [int]$matches['port']
    if ($port -lt 1 -or $port -gt 65535) {
        throw 'Invalid KAPSORA_HTTP_ADDR: port must be between 1 and 65535.'
    }
    $hostName = $matches['host']
    if (-not $hostName -or $hostName -eq '0.0.0.0') { $hostName = '127.0.0.1' }
    if ($hostName -eq '[::]') { $hostName = '[::1]' }
    $script:apiHealth = "http://${hostName}:${port}/health/ready"
    $script:appPorts = @(5181, 5182, 5183, $port) | Select-Object -Unique
}

function Get-DemoListeners {
    @(Get-NetTCPConnection -State Listen -LocalPort $appPorts -ErrorAction SilentlyContinue |
        Select-Object LocalPort, OwningProcess -Unique)
}

function Format-DemoListeners($listeners) {
    (@($listeners) | Sort-Object LocalPort, OwningProcess |
        ForEach-Object { '{0} (PID {1})' -f $_.LocalPort, $_.OwningProcess }) -join ', '
}

function Test-DemoListenerOwned($listener, $runs) {
    try {
        $identity = Get-DevProcessIdentity ([int]$listener.OwningProcess)
        if ($null -eq $identity) { return $false }
        foreach ($run in @($runs)) {
            if ([KapsoraDevJob]::Contains($run.Job, [int]$identity.Id, [long]$identity.Created)) {
                return $true
            }
        }
    } catch { return $false }
    return $false
}

function Assert-NoForeignDemoListeners($runs) {
    $foreign = @(Get-DemoListeners | Where-Object { -not (Test-DemoListenerOwned $_ $runs) })
    if ($foreign.Count -gt 0) {
        throw ('Application ports are occupied by foreign or unverifiable processes: ' +
            (Format-DemoListeners $foreign) + '. Listed processes were left untouched.')
    }
}

function Test-OwnedAppListeners($runs) {
    $listeners = @(Get-DemoListeners)
    foreach ($port in $appPorts) {
        if ($port -notin @($listeners | ForEach-Object { $_.LocalPort })) { return $false }
    }
    foreach ($listener in $listeners) {
        if (-not (Test-DemoListenerOwned $listener $runs)) { return $false }
    }
    return $true
}

function Get-AppProbe {
    [pscustomobject]@{
        API = (Test-Http $apiHealth)
        Admin = (Test-Http $door)
        Provider = (Test-Http ($door + 'portal/'))
        Member = (Test-Http ($door + 'uye/'))
    }
}

function Test-AppReady {
    $probe = Get-AppProbe
    $probe.API -and $probe.Admin -and $probe.Provider -and $probe.Member
}

function Get-AppStartupDeadline { [datetime]::UtcNow.AddSeconds(75) }

function Get-ValidatedOwnedRuns {
    $owned = @()
    if (-not (Test-Path -LiteralPath $runsPath -PathType Container)) { return $owned }
    foreach ($run in @(Get-ChildItem -LiteralPath $runsPath -Directory -ErrorAction SilentlyContinue)) {
        if (($run.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { continue }
        $statePath = Join-Path $run.FullName 'state.json'
        if (-not (Test-Path -LiteralPath $statePath -PathType Leaf)) { continue }
        try {
            if (((Get-Item -LiteralPath $statePath).Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { continue }
            $resolved = (Resolve-Path -LiteralPath $statePath).Path
            if (-not $resolved.StartsWith($runsPath + [IO.Path]::DirectorySeparatorChar,
                    [StringComparison]::OrdinalIgnoreCase)) { continue }
            $state = Get-Content -LiteralPath $resolved -Raw | ConvertFrom-Json
            if ($state.JobName -cnotmatch '^Local\\KapsoraDev-[0-9a-f]{32}$') { continue }
            if (-not (Test-DevProcessIdentity $state.Supervisor)) { continue }
            $job = [KapsoraDevJob]::Open([string]$state.JobName)
            if ($job -eq [IntPtr]::Zero) { continue }
            $owned += [pscustomobject]@{ RunPath = $run.FullName; JobName = [string]$state.JobName; Job = $job; Supervisor = $state.Supervisor }
        } catch { continue }
    }
    return $owned
}

function Close-ValidatedRuns($runs) {
    foreach ($run in @($runs)) {
        if ($run.Job -ne [IntPtr]::Zero) { [KapsoraDevJob]::Close($run.Job) }
    }
}

function Stop-ValidatedRuns($runs) {
    foreach ($run in @($runs)) {
        [IO.File]::WriteAllText((Join-Path $run.RunPath 'stop.signal'), '')
        [void][KapsoraDevJob]::Terminate($run.Job)
    }
    $deadline = [datetime]::UtcNow.AddSeconds(25)
    do {
        if (@(Get-DemoListeners).Count -eq 0) { return }
        Start-Sleep -Milliseconds 500
    } while ([datetime]::UtcNow -lt $deadline)
    throw ('Owned app jobs stopped, but application ports remain occupied: ' +
        (Format-DemoListeners (Get-DemoListeners)))
}

function Stop-NewAppRun($run, $helper) {
    try { [IO.File]::WriteAllText((Join-Path $run.RunPath 'stop.signal'), '') }
    catch { Write-Warning 'New app run stop signal could not be written; terminating its verified job.' }
    [void][KapsoraDevJob]::Terminate($run.Job)
    $deadline = [datetime]::UtcNow.AddSeconds(10)
    do {
        $helper.Process.Refresh()
        if ($helper.Process.HasExited) {
            $helper.Process.WaitForExit()
            return
        }
        Start-Sleep -Milliseconds 200
    } while ([datetime]::UtcNow -lt $deadline)
    throw "New app run was signaled and its job was terminated, but its supervisor did not exit within ten seconds. Inspect $($helper.OutLog) and $($helper.ErrLog)."
}

function Get-NativeProbe {
    $pgHost = '127.0.0.1'; $pgPort = 5432
    if ($env:KAPSORA_DATABASE_URL -match '@([^:/]+):(\d+)/') {
        $pgHost = $matches[1]; $pgPort = [int]$matches[2]
    }
    $minio = Get-EnvOrDefault 'KAPSORA_MINIO_ADDR' '127.0.0.1:9000'
    $clam = Get-EnvOrDefault 'KAPSORA_CLAMAV_ADDR' '127.0.0.1:3310'
    $mail = Get-EnvOrDefault 'KAPSORA_MAILPIT_UI_ADDR' '127.0.0.1:8025'
    $clamParts = $clam.Split(':')
    [pscustomobject]@{
        PgAddress = ('{0}:{1}' -f $pgHost, $pgPort)
        PostgreSQL = (Test-TcpPort $pgHost $pgPort)
        MinIO = (Test-Http ('http://{0}/minio/health/live' -f $minio))
        Clamd = (Test-ClamdPing $clamParts[0] ([int]$clamParts[-1]))
        Mailpit = (Test-Http ('http://{0}/livez' -f $mail))
    }
}

function Start-DemoHelper([string]$scriptPath, [string]$label, [string[]]$helperArgs = @()) {
    if (-not (Test-Path -LiteralPath $logDir)) {
        [void](New-Item -ItemType Directory -Path $logDir -Force)
    }
    $stamp = [datetime]::UtcNow.ToString('yyyyMMddTHHmmssfff')
    $outLog = Join-Path $logDir "demo-$label-$stamp.out.log"
    $errLog = Join-Path $logDir "demo-$label-$stamp.err.log"
    $args = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', ('"' + $scriptPath + '"')) + $helperArgs
    $process = Start-Process -FilePath 'powershell.exe' -WindowStyle Hidden -PassThru -WorkingDirectory $root -ArgumentList $args -RedirectStandardOutput $outLog -RedirectStandardError $errLog
    # Start-Process may release its Process handle before ExitCode is read. Retain
    # the OS handle now, including for a child that exits almost immediately.
    [void]$process.Handle
    [pscustomobject]@{ Process = $process; OutLog = $outLog; ErrLog = $errLog }
}

function Invoke-DemoStart {
    Import-DotEnv
    Set-DemoAppEndpoints
    $native = Get-NativeProbe
    if (-not $native.PostgreSQL) {
        throw "PostgreSQL $($native.PgAddress) is unreachable. Start the postgresql-x64-18 Windows service, then run this launcher again. No database setup was attempted."
    }

    $owned = @(Get-ValidatedOwnedRuns)
    try {
        Assert-NoForeignDemoListeners $owned
        if ($owned.Count -gt 0 -and (Test-AppReady) -and (Test-OwnedAppListeners $owned) -and $native.MinIO -and $native.Clamd -and $native.Mailpit) {
            return
        }
    } finally { Close-ValidatedRuns $owned }

    if (-not ($native.MinIO -and $native.Clamd -and $native.Mailpit)) {
        $helper = Start-DemoHelper (Join-Path $root 'scripts\native\up.ps1') 'native-up'
        Write-Host "Starting native services with normal freshclam. Logs: $($helper.OutLog), $($helper.ErrLog)"
        $deadline = [datetime]::UtcNow.AddSeconds(600)
        while (-not $helper.Process.HasExited -and [datetime]::UtcNow -lt $deadline) {
            Start-Sleep -Seconds 1
            $helper.Process.Refresh()
        }
        if (-not $helper.Process.HasExited) {
            # This Process object retains the handle returned by Start-Process, so
            # termination cannot target a later process that reused its numeric PID.
            try { $helper.Process.Kill() } catch {}
            throw "Native startup exceeded 600 seconds. Inspect $($helper.OutLog) and $($helper.ErrLog)."
        }
        $helper.Process.WaitForExit()
        $native = Get-NativeProbe
        $missing = @('PostgreSQL', 'MinIO', 'Clamd', 'Mailpit') | Where-Object { -not $native.$_ }
        if ($helper.Process.ExitCode -ne 0 -or @($missing).Count -gt 0) {
            throw "Native startup failed (exit $($helper.Process.ExitCode); unhealthy: $($missing -join ', ')). Inspect $($helper.OutLog) and $($helper.ErrLog)."
        }
    }

    $owned = @(Get-ValidatedOwnedRuns)
    try {
        Assert-NoForeignDemoListeners $owned
        if ($owned.Count -gt 0 -and (Test-AppReady) -and (Test-OwnedAppListeners $owned)) { return }
        if ($owned.Count -gt 0) {
            Write-Host 'Recovering an unhealthy workspace-owned app run.'
            Stop-ValidatedRuns $owned
        }
    } finally { Close-ValidatedRuns $owned }

    $listeners = @(Get-DemoListeners)
    if ($listeners.Count -gt 0) {
        throw ('Application ports are occupied by foreign or unverifiable processes: ' +
            (Format-DemoListeners $listeners) + '. No process was stopped.')
    }

    $helper = Start-DemoHelper (Join-Path $root 'scripts\dev.ps1') 'dev-up' @('up')
    $helperIdentity = [pscustomobject]@{
        Id = $helper.Process.Id
        Created = $helper.Process.StartTime.ToUniversalTime().Ticks
    }
    Write-Host "Starting application services. Logs: $($helper.OutLog), $($helper.ErrLog)"
    $deadline = Get-AppStartupDeadline
    do {
        Start-Sleep -Seconds 2
        $owned = @(Get-ValidatedOwnedRuns)
        try {
            try { Assert-NoForeignDemoListeners $owned }
            catch {
                $foreignError = $_.Exception.Message
                $fresh = @($owned | Where-Object {
                    [int]$_.Supervisor.Id -eq [int]$helperIdentity.Id -and
                    [long]$_.Supervisor.Created -eq [long]$helperIdentity.Created
                })
                if ($fresh.Count -eq 1) {
                    try { Stop-NewAppRun $fresh[0] $helper }
                    catch { throw "$foreignError New app run cleanup failed: $($_.Exception.Message) Inspect $($helper.OutLog) and $($helper.ErrLog)." }
                    throw "$foreignError Newly started app run was stopped. Inspect $($helper.OutLog) and $($helper.ErrLog)."
                }
                throw "$foreignError New run ownership could not be verified, so it was left untouched. Inspect $($helper.OutLog) and $($helper.ErrLog)."
            }
            if ($owned.Count -gt 0 -and (Test-AppReady) -and (Test-OwnedAppListeners $owned)) { return }
        } finally { Close-ValidatedRuns $owned }
        $helper.Process.Refresh()
        if ($helper.Process.HasExited) {
            $helper.Process.WaitForExit()
            throw "Application startup exited with code $($helper.Process.ExitCode). Inspect $($helper.OutLog) and $($helper.ErrLog)."
        }
    } while ([datetime]::UtcNow -lt $deadline)
    $probe = Get-AppProbe
    $missing = @('API', 'Admin', 'Provider', 'Member') | Where-Object { -not $probe.$_ }
    $owned = @(Get-ValidatedOwnedRuns)
    $fresh = @($owned | Where-Object {
        [int]$_.Supervisor.Id -eq [int]$helperIdentity.Id -and
        [long]$_.Supervisor.Created -eq [long]$helperIdentity.Created
    })
    try {
        if ($fresh.Count -eq 1) {
            Stop-NewAppRun $fresh[0] $helper
            throw "Application startup exceeded 75 seconds (unhealthy: $($missing -join ', ')); newly started app run was stopped. Inspect $($helper.OutLog) and $($helper.ErrLog)."
        }
        throw "Application startup exceeded 75 seconds (unhealthy: $($missing -join ', ')); new run ownership could not be verified, so it was left untouched. Inspect $($helper.OutLog) and $($helper.ErrLog)."
    } finally { Close-ValidatedRuns $owned }
}

function Get-DemoMutexName {
    $sha = [Security.Cryptography.SHA256]::Create()
    try { $hash = [BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($root.ToLowerInvariant()))).Replace('-', '').Substring(0, 24) }
    finally { $sha.Dispose() }
    return "Local\KapsoraDemo-$hash"
}

function Enter-DemoMutex([int]$timeoutSeconds = 30) {
    $mutex = New-Object System.Threading.Mutex($false, (Get-DemoMutexName))
    try {
        try { $locked = $mutex.WaitOne([TimeSpan]::FromSeconds($timeoutSeconds)) }
        catch [System.Threading.AbandonedMutexException] { $locked = $true }
        if (-not $locked) { throw 'Another launch for this workspace is in progress; try again after it finishes.' }
        return $mutex
    } catch {
        $mutex.Dispose()
        throw
    }
}

if ($FunctionsOnly) { return }
$mutex = $null
$exitCode = 0
try {
    $mutex = Enter-DemoMutex
    Invoke-DemoStart
    Write-Host "KAPSORA demo ready: $door"
    if (-not $NoOpen) {
        Start-Process -FilePath (Join-Path $PSScriptRoot 'KAPSORA-Demo-Rehberi.html')
        Start-Process -FilePath $door
    }
} catch {
    Write-Host ("KAPSORA demo could not start: " + $_.Exception.Message) -ForegroundColor Red
    $exitCode = 1
} finally {
    if ($null -ne $mutex) { $mutex.ReleaseMutex(); $mutex.Dispose() }
}
exit $exitCode
