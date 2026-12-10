# Use the repository's pinned linter and project-selected Go compiler.
param(
    [switch]$InstallOnly,
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$LintArguments
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
$savedGobIN = $env:GOBIN
$savedToolchain = $env:GOTOOLCHAIN
$savedPath = $env:PATH
try {
    $lintVersion = (Get-Content -LiteralPath (Join-Path $repoRoot '.golangci-version') -Raw).Trim()
    if ($lintVersion -notmatch '\A[0-9]+\.[0-9]+\.[0-9]+\z') { throw 'Invalid .golangci-version' }

    # Resolve automatic project toolchain selection before restricting installation.
    $goInfo = @(go env GOROOT GOVERSION GOOS GOARCH)
    if ($LASTEXITCODE -ne 0 -or $goInfo.Count -ne 4) { throw 'Cannot resolve project Go toolchain' }
    $goRoot, $goVersion, $goOS, $goArch = $goInfo
    if ($goVersion -notmatch '\Ago[0-9]+\.[0-9]+(?:\.[0-9]+)?(?:[a-z]+[0-9]+)?\z') { throw 'Unsupported Go version identifier' }
    if ($goOS -notmatch '\A[a-z0-9]+\z' -or $goArch -notmatch '\A[a-z0-9]+\z') { throw 'Invalid Go platform identifier' }
    $compiler = Join-Path $goRoot 'bin/go.exe'
    $toolDir = Join-Path $repoRoot "tmp/tools/golangci-lint/$lintVersion/$goVersion/${goOS}_${goArch}/bin"
    $lintExe = Join-Path $toolDir 'golangci-lint.exe'

    function Test-LintBinary {
        if (-not (Test-Path -LiteralPath $lintExe -PathType Leaf)) { return $false }
        $metadata = @(& $compiler version -m $lintExe)
        if ($LASTEXITCODE -ne 0) { return $false }
        $compilerPattern = ':\s+' + [regex]::Escape($goVersion) + '$'
        $modulePattern = '^\s*mod\s+github\.com/golangci/golangci-lint/v2\s+v' + [regex]::Escape($lintVersion) + '(?:\s|$)'
        $osPattern = '^\s*build\s+GOOS=' + [regex]::Escape($goOS) + '$'
        $archPattern = '^\s*build\s+GOARCH=' + [regex]::Escape($goArch) + '$'
        return ($metadata[0] -match $compilerPattern) -and [bool]($metadata -match $modulePattern) -and
            [bool]($metadata -match $osPattern) -and [bool]($metadata -match $archPattern)
    }

    $env:GOTOOLCHAIN = 'local'
    $env:GOBIN = $toolDir
    $env:PATH = (Join-Path $goRoot 'bin') + [IO.Path]::PathSeparator + $savedPath
    if (-not (Test-LintBinary)) {
        New-Item -ItemType Directory -Path $toolDir -Force | Out-Null
        & $compiler install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$lintVersion"
        if ($LASTEXITCODE -ne 0) { throw 'Pinned golangci-lint installation failed' }
        if (-not (Test-LintBinary)) { throw 'Installed linter version/compiler verification failed' }
    }
    if ($InstallOnly) { $lintExit = 0 }
    else {
        if (-not $LintArguments) { $LintArguments = @('run', './...') }
        if ($LintArguments[0] -eq 'run' -and $LintArguments -contains './...') {
            $packageRows = @(& $compiler list -e -f '{{.ImportPath}}|{{.Dir}}' './...')
            if ($LASTEXITCODE -ne 0) { throw 'Cannot discover Go packages' }
            $packages = @()
            $skipped = 0
            foreach ($row in $packageRows) {
                $parts = $row -split '\|', 2
                if (-not $parts[0]) { throw 'Invalid Go package discovery result' }
                if ($parts.Count -eq 2 -and $parts[1]) {
                    git -C $parts[1] check-ignore -q -- .
                    $ignoreExit = $LASTEXITCODE
                    if ($ignoreExit -gt 1) { throw 'Cannot inspect package ignore status' }
                    if ($ignoreExit -eq 0) {
                        $tracked = @(git -C $parts[1] ls-files --cached -- .)
                        if ($LASTEXITCODE -ne 0) { throw 'Cannot inspect tracked package files' }
                        if ($tracked.Count -eq 0) { $skipped++; continue }
                    }
                    $prefix = @(git -C $parts[1] rev-parse --show-prefix)
                    if ($LASTEXITCODE -ne 0 -or $prefix.Count -gt 1) { throw 'Cannot resolve package directory' }
                    $packages += './' + ($prefix -join '').TrimEnd('/')
                }
                else { $packages += $parts[0] }
            }
            if ($packages.Count -eq 0) { throw 'No maintained Go packages discovered' }
            $forwarded = @()
            foreach ($argument in $LintArguments) {
                if ($argument -eq './...') { $forwarded += $packages }
                else { $forwarded += $argument }
            }
            $LintArguments = $forwarded
            Write-Output "Linting $($packages.Count) maintained packages; skipped $skipped ignored, untracked scratch packages."
        }
        & $lintExe @LintArguments
        $lintExit = $LASTEXITCODE
    }
}
finally {
    $env:GOBIN = $savedGobIN
    $env:GOTOOLCHAIN = $savedToolchain
    $env:PATH = $savedPath
    Pop-Location
}
exit $lintExit
