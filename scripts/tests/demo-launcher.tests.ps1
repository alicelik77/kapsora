# Isolated launcher flow tests. No native service, dev job or database is touched.
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot '..\demo\Start-CustomerDemo.ps1') -FunctionsOnly
$realStartDemoHelper = ${function:Start-DemoHelper}

function Assert([bool]$condition, [string]$message) {
    if (-not $condition) { throw $message }
}

function Set-Scenario([string]$name) {
    $script:scenario = [pscustomobject]@{
        Name = $name; Probes = 0; OwnedCalls = 0; ReadyCalls = 0; Stops = 0
        Starts = (New-Object System.Collections.ArrayList)
        StoppedRuns = @(); HelperCreated = [datetime]::MinValue
    }
}
function Import-DotEnv {}
function Get-NativeProbe {
    $script:scenario.Probes++
    $healthy = $script:scenario.Name -notin @('cold', 'native-fail') -or $script:scenario.Probes -gt 1
    if ($script:scenario.Name -eq 'native-fail') { $healthy = $false }
    [pscustomobject]@{ PgAddress = '127.0.0.1:5432'; PostgreSQL = ($script:scenario.Name -ne 'pg-down')
        MinIO = $healthy; Clamd = $healthy; Mailpit = $healthy }
}
function Get-ValidatedOwnedRuns {
    $script:scenario.OwnedCalls++
    if ($script:scenario.Name -in @('reuse', 'recover', 'foreign-owned')) {
        return [pscustomobject]@{ Job = [IntPtr]1; RunPath = 'existing'; Supervisor = [pscustomobject]@{ Id = 11; Created = 11 } }
    }
    if ($script:scenario.Name -eq 'cold' -and $script:scenario.OwnedCalls -gt 2) {
        return [pscustomobject]@{ Job = [IntPtr]1; RunPath = 'existing'; Supervisor = [pscustomobject]@{ Id = 11; Created = 11 } }
    }
    if ($script:scenario.Name -in @('app-timeout', 'app-timeout-unverified', 'late-foreign') -and $script:scenario.Starts.Contains('dev-up')) {
        if ($script:scenario.Name -eq 'app-timeout-unverified') {
            return [pscustomobject]@{ Job = [IntPtr]2; RunPath = 'other'; Supervisor = [pscustomobject]@{ Id = 12345; Created = 12345 } }
        }
        return @(
            [pscustomobject]@{ Job = [IntPtr]1; RunPath = 'fresh'; Supervisor = [pscustomobject]@{ Id = 99999; Created = $script:scenario.HelperCreated.ToUniversalTime().Ticks } },
            [pscustomobject]@{ Job = [IntPtr]2; RunPath = 'other'; Supervisor = [pscustomobject]@{ Id = 12345; Created = 12345 } }
        )
    }
}
function Close-ValidatedRuns($runs) {}
function Stop-ValidatedRuns($runs) {
    $script:scenario.Stops++
    $script:scenario.StoppedRuns = @($runs | ForEach-Object { $_.RunPath })
}
function Stop-NewAppRun($run, $helper) {
    $script:scenario.Stops++
    $script:scenario.StoppedRuns = @($run.RunPath)
}
function Test-AppReady {
    $script:scenario.ReadyCalls++
    if ($script:scenario.Name -eq 'recover') { return $script:scenario.ReadyCalls -gt 2 }
    if ($script:scenario.Name -in @('app-timeout', 'app-timeout-unverified')) { return $false }
    return $true
}
function Get-DemoListeners {
    if ($script:scenario.Name -in @('foreign', 'foreign-owned') -or
        ($script:scenario.Name -eq 'late-foreign' -and $script:scenario.Starts.Contains('dev-up'))) {
        return [pscustomobject]@{ LocalPort = 8090; OwningProcess = 12345 }
    }
    if ($script:scenario.Name -eq 'reuse' -or
        ($script:scenario.Name -eq 'recover' -and ($script:scenario.Stops -eq 0 -or $script:scenario.Starts.Contains('dev-up'))) -or
        ($script:scenario.Name -eq 'cold' -and $script:scenario.Starts.Contains('dev-up'))) {
        return @($appPorts | ForEach-Object { [pscustomobject]@{ LocalPort = $_; OwningProcess = 11 } })
    }
}
function Test-DemoListenerOwned($listener, $runs) {
    return ($listener.OwningProcess -eq 11 -and @($runs).Count -gt 0)
}
function Start-Sleep { param($Seconds, $Milliseconds) }
function Start-DemoHelper([string]$scriptPath, [string]$label, [string[]]$helperArgs = @()) {
    [void]$script:scenario.Starts.Add($label)
    $script:scenario.HelperCreated = [datetime]::UtcNow
    $process = [pscustomobject]@{ HasExited = ($label -eq 'native-up' -or $script:scenario.Name -eq 'app-exit')
        ExitCode = $(if ($script:scenario.Name -eq 'app-exit') { 7 } else { 0 }); Id = 99999; StartTime = $script:scenario.HelperCreated }
    $process | Add-Member ScriptMethod Refresh { }
    $process | Add-Member ScriptMethod WaitForExit { }
    [pscustomobject]@{ Process = $process; OutLog = 'mock.out.log'; ErrLog = 'mock.err.log' }
}

Set-Scenario 'reuse'
Invoke-DemoStart
Assert ($scenario.Starts.Count -eq 0 -and $scenario.Stops -eq 0) 'healthy owned run must be reused'

Set-Scenario 'pg-down'
$failed = $false
try { Invoke-DemoStart } catch { $failed = $_.Exception.Message -like '*postgresql-x64-18 Windows service*' }
Assert ($failed -and $scenario.Starts.Count -eq 0 -and $scenario.Stops -eq 0) 'missing PostgreSQL must stop before native startup'

Set-Scenario 'cold'
Invoke-DemoStart
Assert (($scenario.Starts -join ',') -eq 'native-up,dev-up') 'cold start must launch native services before apps'
Assert ($scenario.Stops -eq 0) 'cold start stopped an app job'

Set-Scenario 'native-fail'
$failed = $false
try { Invoke-DemoStart } catch { $failed = $_.Exception.Message -like '*Native startup failed*' }
Assert ($failed -and ($scenario.Starts -join ',') -eq 'native-up') 'native failure must abort before dev-up'

Set-Scenario 'recover'
Invoke-DemoStart
Assert ($scenario.Stops -eq 1 -and ($scenario.Starts -join ',') -eq 'dev-up') 'only unhealthy owned app run should be recovered'

Set-Scenario 'foreign'
$failed = $false
try { Invoke-DemoStart } catch { $failed = $_.Exception.Message -like '*8090 (PID 12345)*' }
Assert ($failed -and $scenario.Stops -eq 0 -and $scenario.Starts.Count -eq 0) 'foreign port must abort untouched with PID'

Set-Scenario 'foreign-owned'
$failed = $false
try { Invoke-DemoStart } catch { $failed = $_.Exception.Message -like '*8090 (PID 12345)*' }
Assert ($failed -and $scenario.Stops -eq 0 -and $scenario.Starts.Count -eq 0) 'foreign listener with an owned run must abort without recovery'

Set-Scenario 'app-exit'
$failed = $false
try { Invoke-DemoStart } catch {
    $failed = $_.Exception.Message -like '*exited with code 7*' -and $_.Exception.Message -like '*mock.err.log*'
}
Assert ($failed -and ($scenario.Starts -join ',') -eq 'dev-up') 'early app exit must report exit code and logs'

function Get-AppStartupDeadline { [datetime]::UtcNow.AddSeconds(-1) }
function Get-AppProbe { [pscustomobject]@{ API = $false; Admin = $true; Provider = $false; Member = $true } }
Set-Scenario 'app-timeout'
$failed = $false
try { Invoke-DemoStart } catch {
    $failed = $_.Exception.Message -like '*unhealthy: API, Provider*' -and $_.Exception.Message -like '*newly started app run was stopped*' -and $_.Exception.Message -like '*mock.out.log*'
}
Assert ($failed -and ($scenario.Starts -join ',') -eq 'dev-up' -and $scenario.Stops -eq 1 -and ($scenario.StoppedRuns -join ',') -eq 'fresh') 'app timeout must stop only its new run and name failed probes and logs'

Set-Scenario 'app-timeout-unverified'
$failed = $false
try { Invoke-DemoStart } catch { $failed = $_.Exception.Message -like '*ownership could not be verified*' }
Assert ($failed -and $scenario.Stops -eq 0) 'app timeout must leave unverified and unrelated runs untouched'

Set-Scenario 'late-foreign'
$failed = $false
try { Invoke-DemoStart } catch {
    $failed = $_.Exception.Message -like '*8090 (PID 12345)*' -and $_.Exception.Message -like '*Newly started app run was stopped*' -and $_.Exception.Message -like '*mock.err.log*'
}
Assert ($failed -and $scenario.Stops -eq 1 -and ($scenario.StoppedRuns -join ',') -eq 'fresh') 'late foreign listener must leave foreign and other owned runs untouched while stopping the fresh run'

$oldHttpAddr = $env:KAPSORA_HTTP_ADDR
try {
    foreach ($case in @(
        @{ Address = ':8080'; Port = 8080; Health = 'http://127.0.0.1:8080/health/ready' },
        @{ Address = '127.0.0.1:8091'; Port = 8091; Health = 'http://127.0.0.1:8091/health/ready' },
        @{ Address = '0.0.0.0:8092'; Port = 8092; Health = 'http://127.0.0.1:8092/health/ready' },
        @{ Address = '[::]:8093'; Port = 8093; Health = 'http://[::1]:8093/health/ready' }
    )) {
        $env:KAPSORA_HTTP_ADDR = $case.Address
        Set-DemoAppEndpoints
        Assert ($apiHealth -eq $case.Health -and $appPorts -contains $case.Port) "API endpoint mismatch for $($case.Address)"
    }
    Remove-Item Env:KAPSORA_HTTP_ADDR
    Set-DemoAppEndpoints
    Assert ($apiHealth -eq 'http://127.0.0.1:8080/health/ready' -and $appPorts -contains 8080) 'default API port must match dev-up.ps1'

    $env:KAPSORA_HTTP_ADDR = 'not-an-address'
    Set-Scenario 'invalid-address'
    $failed = $false
    try { Invoke-DemoStart } catch { $failed = $_.Exception.Message -like '*Invalid KAPSORA_HTTP_ADDR*' }
    Assert ($failed -and $scenario.Starts.Count -eq 0 -and $scenario.Stops -eq 0) 'invalid API address must fail before any helper or stop'
    $env:KAPSORA_HTTP_ADDR = 'user:secret@localhost:8090'
    $failed = $false
    try { Set-DemoAppEndpoints } catch {
        $failed = $_.Exception.Message -like '*Invalid KAPSORA_HTTP_ADDR*' -and $_.Exception.Message -notlike '*secret*'
    }
    Assert $failed 'invalid API address error must not reveal its value'
} finally {
    if ($null -eq $oldHttpAddr) { Remove-Item Env:KAPSORA_HTTP_ADDR -ErrorAction SilentlyContinue }
    else { $env:KAPSORA_HTTP_ADDR = $oldHttpAddr }
}

$launcher = (Resolve-Path (Join-Path $PSScriptRoot '..\demo\Start-CustomerDemo.ps1')).Path
$name = Get-DemoMutexName
$mutex = New-Object System.Threading.Mutex($false, $name)
try {
    Assert ($mutex.WaitOne(0)) 'failed to acquire workspace launcher lock'
    $job = Start-Job -ScriptBlock {
        param($scriptPath)
        . $scriptPath -FunctionsOnly
        try {
            $other = Enter-DemoMutex 0
            $other.ReleaseMutex(); $other.Dispose()
            return $true
        } catch { return $false }
    } -ArgumentList $launcher
    try {
        $otherAcquired = Receive-Job -Job (Wait-Job -Job $job) -ErrorAction Stop
        Assert (-not $otherAcquired) 'concurrent launcher acquired workspace mutex'
    } finally { Remove-Job -Job $job -Force }
} finally { $mutex.ReleaseMutex(); $mutex.Dispose() }

$abandoned = Start-Job -ScriptBlock {
    param($mutexName)
    $owner = New-Object System.Threading.Mutex($false, $mutexName)
    [void]$owner.WaitOne(0)
    # End this runspace without releasing, as a crashed launcher would.
} -ArgumentList $name
try { [void](Wait-Job -Job $abandoned) } finally { Remove-Job -Job $abandoned -Force }
$recovered = Enter-DemoMutex 1
try { Assert ($null -ne $recovered) 'abandoned workspace lock was not recovered' }
finally { $recovered.ReleaseMutex(); $recovered.Dispose() }

foreach ($code in @(0, 23)) {
    $probeScript = Join-Path $root ('tmp\launcher-exit-probe-' + [guid]::NewGuid().ToString('N') + '.ps1')
    Set-Content -LiteralPath $probeScript -Value "exit $code" -Encoding Ascii
    $helper = $null
    try {
        $helper = & $realStartDemoHelper $probeScript 'exit-probe'
        $deadline = [datetime]::UtcNow.AddSeconds(10)
        while (-not $helper.Process.HasExited -and [datetime]::UtcNow -lt $deadline) {
            [System.Threading.Thread]::Sleep(25)
            $helper.Process.Refresh()
        }
        Assert ($helper.Process.HasExited) "real child exit $code timed out"
        $helper.Process.WaitForExit()
        Assert ($helper.Process.ExitCode -eq $code) "real child exit $code was reported as $($helper.Process.ExitCode)"
    } finally {
        Remove-Item -LiteralPath $probeScript -ErrorAction SilentlyContinue
        if ($null -ne $helper) {
            Remove-Item -LiteralPath $helper.OutLog, $helper.ErrLog -ErrorAction SilentlyContinue
        }
    }
}

Write-Host 'demo-launcher flow tests: PASS'
