# Pure release payload checks. No compiler, package manager, service, or database is started.
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot '..\release\Build-CustomerTestRelease.ps1') -FunctionsOnly

function Assert([bool]$condition, [string]$message) { if (-not $condition) { throw $message } }
function Expect-Failure([scriptblock]$action, [string]$message) {
    $failed = $false
    try { & $action } catch { $failed = $true }
    Assert $failed $message
}

Assert (Test-ReleaseSourcePath 'cmd/api/main.go') 'Go source must affect provenance'
Assert (Test-ReleaseSourcePath 'web/apps/member/src/App.tsx') 'Web source must affect provenance'
Assert (-not (Test-ReleaseSourcePath 'web/apps/member/dist/index.html')) 'Build output must not affect provenance'
Assert (-not (Test-ReleaseSourcePath 'web/apps/member/.env.production')) 'Local env must not enter provenance'
Assert (-not (Test-ReleaseSourcePath '.env')) 'Root env must not enter provenance'

$testRoot = Join-Path ([IO.Path]::GetTempPath()) ('kapsora-release-test-' + [guid]::NewGuid().ToString('N'))
[void](New-Item -ItemType Directory -Path $testRoot)
try {
    $dist = Join-Path $testRoot 'dist'
    [void](New-Item -ItemType Directory -Path (Join-Path $dist 'customer-test') -Force)
    Assert-PlainOutputPath $dist (Join-Path $dist 'customer-test')
    Expect-Failure { Assert-PlainOutputPath $dist (Join-Path $testRoot 'outside') } 'Output outside dist must be rejected'
    $elf = Join-Path $testRoot 'api'
    $header = [byte[]]::new(20)
    $header[0] = 0x7f; $header[1] = 0x45; $header[2] = 0x4c; $header[3] = 0x46
    $header[4] = 2; $header[5] = 1; $header[18] = 0x3e
    [IO.File]::WriteAllBytes($elf, $header)
    Assert-LinuxAmd64Elf $elf
    $header[18] = 0x28
    [IO.File]::WriteAllBytes($elf, $header)
    Expect-Failure { Assert-LinuxAmd64Elf $elf } 'ARM ELF must be rejected'
    [IO.File]::WriteAllText($elf, 'MZ')
    Expect-Failure { Assert-LinuxAmd64Elf $elf } 'Windows PE must be rejected'

    $stage = Join-Path $testRoot 'stage'
    foreach ($bin in $bins) {
        $target = Join-Path $stage "bin/$bin"
        [void](New-Item -ItemType Directory -Path (Split-Path -Parent $target) -Force)
        $header[18] = 0x3e
        [IO.File]::WriteAllBytes($target, $header)
    }
    foreach ($app in $apps.Keys) {
        $dir = Join-Path $stage "web/$app"
        [void](New-Item -ItemType Directory -Path (Join-Path $dir 'assets') -Force)
        [IO.File]::WriteAllText((Join-Path $dir 'index.html'), '<html></html>')
        [IO.File]::WriteAllText((Join-Path $dir 'assets/app.js'), 'ok')
    }
    foreach ($path in $deployFiles) {
        $target = Join-Path $stage "deploy/$path"
        [void](New-Item -ItemType Directory -Path (Split-Path -Parent $target) -Force)
        [IO.File]::WriteAllText($target, 'ok')
    }
    Assert-ReleasePayload $stage
    $secret = Join-Path $stage 'web/member/assets/.env.production'
    [IO.File]::WriteAllText($secret, 'secret=must-not-ship')
    Expect-Failure { Assert-ReleasePayload $stage } 'Nested env file must be rejected'
    Remove-Item -LiteralPath $secret
    $secret = Join-Path $stage 'web/member/assets/secret.env'
    [IO.File]::WriteAllText($secret, 'secret=must-not-ship')
    Expect-Failure { Assert-ReleasePayload $stage } 'Env-suffixed file must be rejected'
    Remove-Item -LiteralPath $secret
    $mock = Join-Path $stage 'web/member/assets/mockServiceWorker.js'
    [IO.File]::WriteAllText($mock, 'mock')
    Expect-Failure { Assert-ReleasePayload $stage } 'Nested mock worker must be rejected'
    Remove-Item -LiteralPath $mock
    Assert-ReleasePayload $stage

    $originalInvokeNative = ${function:Invoke-Native}
    $oldProviderUrl = [Environment]::GetEnvironmentVariable('VITE_PROVIDER_URL', 'Process')
    $oldUnknown = [Environment]::GetEnvironmentVariable('VITE_CUSTOM_SECRET', 'Process')
    $oldNodeEnv = [Environment]::GetEnvironmentVariable('NODE_ENV', 'Process')
    $script:observedBuilds = @()
    try {
        [Environment]::SetEnvironmentVariable('VITE_PROVIDER_URL', 'https://private.invalid', 'Process')
        [Environment]::SetEnvironmentVariable('VITE_CUSTOM_SECRET', 'private-value', 'Process')
        [Environment]::SetEnvironmentVariable('NODE_ENV', 'development', 'Process')
        function Invoke-Native {
            param([string]$program, [string[]]$arguments, [string]$workingDirectory)
            $script:observedBuilds += [pscustomobject]@{
                ProviderUrl = $env:VITE_PROVIDER_URL; Unknown = $env:VITE_CUSTOM_SECRET
                Base = $env:VITE_BASE_PATH; NodeEnv = $env:NODE_ENV; Mock = $env:VITE_API_MOCK
            }
        }
        Invoke-IsolatedWebBuild $stage
        Assert ($observedBuilds.Count -eq 6) 'Expected typecheck and Vite for all three apps'
        Assert (@($observedBuilds | Where-Object { $_.ProviderUrl -ne '/portal/' -or $_.Unknown -ne '__KAPSORA_RELEASE_UNSET__' -or $_.NodeEnv -ne 'production' -or $_.Mock -ne 'false' }).Count -eq 0) 'Release web environment was not isolated'
        Assert (($observedBuilds | Select-Object -ExpandProperty Base | Select-Object -Unique) -join ',' -eq '/,/portal/,/uye/') 'Wrong app base paths'
        Assert ($env:VITE_PROVIDER_URL -eq 'https://private.invalid' -and $env:VITE_CUSTOM_SECRET -eq 'private-value' -and $env:NODE_ENV -eq 'development') 'Caller environment was not restored'
    } finally {
        Set-Item -Path Function:Invoke-Native -Value $originalInvokeNative
        [Environment]::SetEnvironmentVariable('VITE_PROVIDER_URL', $oldProviderUrl, 'Process')
        [Environment]::SetEnvironmentVariable('VITE_CUSTOM_SECRET', $oldUnknown, 'Process')
        [Environment]::SetEnvironmentVariable('NODE_ENV', $oldNodeEnv, 'Process')
    }
} finally {
    $full = [IO.Path]::GetFullPath($testRoot)
    if ($full.StartsWith([IO.Path]::GetFullPath([IO.Path]::GetTempPath()), [StringComparison]::OrdinalIgnoreCase) -and
        [IO.Path]::GetFileName($full).StartsWith('kapsora-release-test-', [StringComparison]::Ordinal)) {
        Remove-Item -LiteralPath $full -Recurse -Force
    }
}
Write-Output 'customer release helpers: PASS'
