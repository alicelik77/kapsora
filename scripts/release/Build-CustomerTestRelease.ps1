param(
    [switch]$FunctionsOnly,
    [string]$Version,
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$bins = @('api', 'worker', 'scheduler', 'migrate', 'seed', 'keygen')
$apps = [ordered]@{ backoffice = '/'; provider = '/portal/'; member = '/uye/' }
$deployFiles = @('install.sh', 'verify_customer_test_release.py', 'systemd/kapsora-api.service', 'systemd/kapsora-worker.service', 'systemd/kapsora-scheduler.service', 'systemd/kapsora-migrate.service', 'systemd/minio.service', 'nginx/kapsora.conf', 'nginx/snippets/kapsora-proxy.conf', 'caddy/Caddyfile')
$sourceRoots = @('api/', 'cmd/', 'db/', 'deploy/', 'internal/', 'pkg/', 'web/', 'scripts/release/')
$sourceFiles = @('main.go', 'go.mod', 'go.sum', 'package.json', 'pnpm-lock.yaml', 'pnpm-workspace.yaml')

function Invoke-Native([string]$program, [string[]]$arguments, [string]$workingDirectory = $repo) {
    Push-Location $workingDirectory
    try {
        & $program @arguments
        if ($LASTEXITCODE -ne 0) { throw "$program failed with exit code $LASTEXITCODE" }
    } finally { Pop-Location }
}

function Get-ToolVersion([string]$program, [string[]]$arguments) {
    $result = @(& $program @arguments)
    if ($LASTEXITCODE -ne 0 -or $result.Count -eq 0) { throw "Cannot read $program version." }
    return ($result -join ' ').Trim()
}

function Test-ReleaseSourcePath([string]$path) {
    $path = $path.Replace('\', '/')
    if ($path -match '(^|/)(node_modules|dist|\.git)(/|$)' -or $path -match '(^|/)\.env($|\.)') { return $false }
    if ($sourceFiles -contains $path) { return $true }
    foreach ($root in $sourceRoots) { if ($path.StartsWith($root, [StringComparison]::Ordinal)) { return $true } }
    return $false
}

function Assert-PlainOutputPath([string]$distRoot, [string]$outputFull) {
    $distRoot = [IO.Path]::GetFullPath($distRoot).TrimEnd([IO.Path]::DirectorySeparatorChar)
    $outputFull = [IO.Path]::GetFullPath($outputFull).TrimEnd([IO.Path]::DirectorySeparatorChar)
    if (-not $outputFull.StartsWith($distRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) {
        throw 'OutputDirectory must be under workspace/dist.'
    }
    $paths = [System.Collections.Generic.List[string]]::new()
    $paths.Add($distRoot)
    $cursor = $distRoot
    foreach ($part in $outputFull.Substring($distRoot.Length + 1).Split([IO.Path]::DirectorySeparatorChar)) {
        $cursor = Join-Path $cursor $part
        $paths.Add($cursor)
    }
    foreach ($path in $paths) {
        if (-not (Test-Path -LiteralPath $path)) { continue }
        $item = Get-Item -LiteralPath $path -Force
        if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) {
            throw "Release output path contains a junction or symlink: $path"
        }
    }
}

function Get-SourceSnapshot {
    $head = (& git -C $repo rev-parse HEAD).Trim()
    if ($LASTEXITCODE -ne 0) { throw 'Cannot read Git revision.' }
    $raw = & git -C $repo -c core.quotePath=false ls-files --cached --others --exclude-standard -- api cmd db deploy internal pkg web scripts/release main.go go.mod go.sum package.json pnpm-lock.yaml pnpm-workspace.yaml
    if ($LASTEXITCODE -ne 0) { throw 'Cannot enumerate release sources.' }
    $entries = [System.Collections.Generic.List[string]]::new()
    foreach ($path in ($raw | Sort-Object -Unique)) {
        if (-not $path -or -not (Test-ReleaseSourcePath $path)) { continue }
        $full = Join-Path $repo ($path.Replace('/', [IO.Path]::DirectorySeparatorChar))
        if (Test-Path -LiteralPath $full -PathType Leaf) {
            $hash = (Get-FileHash -LiteralPath $full -Algorithm SHA256).Hash.ToLowerInvariant()
            $entries.Add("$path $hash")
        } else { $entries.Add("$path MISSING") }
    }
    $bytes = [Text.Encoding]::UTF8.GetBytes(($entries -join "`n"))
    $sha = [Security.Cryptography.SHA256]::Create()
    try { $fingerprint = [BitConverter]::ToString($sha.ComputeHash($bytes)).Replace('-', '').ToLowerInvariant() }
    finally { $sha.Dispose() }
    $status = @(& git -C $repo status --porcelain=v1 --untracked-files=all -- api cmd db deploy internal pkg web scripts/release main.go go.mod go.sum package.json pnpm-lock.yaml pnpm-workspace.yaml)
    if ($LASTEXITCODE -ne 0) { throw 'Cannot read Git worktree status.' }
    [pscustomobject]@{ revision = $head; sourceSha256 = $fingerprint; sourceFileCount = $entries.Count; dirty = ($status.Count -gt 0); status = $status }
}

function Assert-LinuxAmd64Elf([string]$path) {
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { throw "Missing binary: $path" }
    $stream = [IO.File]::OpenRead($path)
    try {
        $header = [byte[]]::new(20)
        if ($stream.Read($header, 0, $header.Length) -ne $header.Length -or
            $header[0] -ne 0x7f -or $header[1] -ne 0x45 -or $header[2] -ne 0x4c -or $header[3] -ne 0x46 -or
            $header[4] -ne 2 -or $header[5] -ne 1 -or $header[18] -ne 0x3e -or $header[19] -ne 0) {
            throw "Not a Linux amd64 ELF binary: $path"
        }
    } finally { $stream.Dispose() }
}

function Assert-ReleasePayload([string]$stage) {
    foreach ($bin in $bins) { Assert-LinuxAmd64Elf (Join-Path $stage "bin/$bin") }
    foreach ($app in $apps.Keys) {
        $dir = Join-Path $stage "web/$app"
        if (-not (Test-Path -LiteralPath (Join-Path $dir 'index.html') -PathType Leaf)) { throw "Missing $app index.html" }
        $assets = Join-Path $dir 'assets'
        if (-not (Test-Path -LiteralPath $assets -PathType Container) -or
            @((Get-ChildItem -LiteralPath $assets -File -Recurse)).Count -eq 0) { throw "Missing $app assets" }
        if (Test-Path -LiteralPath (Join-Path $dir 'mockServiceWorker.js')) { throw "Mock service worker in $app payload" }
    }
    foreach ($path in $deployFiles) {
        if (-not (Test-Path -LiteralPath (Join-Path $stage "deploy/$path") -PathType Leaf)) { throw "Missing deploy/$path" }
    }
    $allowed = @('bin', 'web', 'deploy', 'manifest.json')
    foreach ($item in (Get-ChildItem -LiteralPath $stage -Force)) {
        if ($allowed -notcontains $item.Name) { throw "Unexpected payload item: $($item.Name)" }
    }
    foreach ($item in (Get-ChildItem -LiteralPath $stage -Recurse -Force)) {
        $name = $item.Name
        if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0 -or
            $name -match '\.env($|\.)|\.(pem|key|p8|p12|pfx|der|jks|keystore|kdbx|sql|sqlite|db|dump|bak)$' -or
            $name -in @('node_modules', '.git', 'accounts.json', 'credentials.json', 'mockServiceWorker.js')) {
            throw "Unsafe payload item: $($item.FullName)"
        }
    }
}

function Get-ReleaseFileHashes([string]$stage) {
    $rows = [System.Collections.Generic.List[object]]::new()
    foreach ($file in (Get-ChildItem -LiteralPath $stage -File -Recurse | Sort-Object FullName)) {
        $prefix = [IO.Path]::GetFullPath($stage).TrimEnd([IO.Path]::DirectorySeparatorChar) + [IO.Path]::DirectorySeparatorChar
        if (-not $file.FullName.StartsWith($prefix, [StringComparison]::OrdinalIgnoreCase)) { throw 'Payload path escaped stage.' }
        $relative = $file.FullName.Substring($prefix.Length).Replace('\', '/')
        if ($relative -eq 'manifest.json') { continue }
        $rows.Add([ordered]@{ path = $relative; sha256 = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant(); bytes = $file.Length })
    }
    return $rows.ToArray()
}

function Invoke-IsolatedWebBuild([string]$stage) {
    $saved = @{}
    foreach ($entry in [Environment]::GetEnvironmentVariables('Process').GetEnumerator()) {
        if ($entry.Key -like 'VITE_*' -or $entry.Key -eq 'NODE_ENV') { $saved[$entry.Key] = [string]$entry.Value }
    }
    $viteNames = [System.Collections.Generic.HashSet[string]]::new([StringComparer]::OrdinalIgnoreCase)
    foreach ($name in $saved.Keys) { if ($name -like 'VITE_*') { [void]$viteNames.Add($name) } }
    foreach ($app in $apps.Keys) {
        foreach ($file in (Get-ChildItem -LiteralPath (Join-Path $repo "web/apps/$app") -File -Filter '.env*' -Force | Where-Object { $_.Name -in @('.env', '.env.local', '.env.production', '.env.production.local') })) {
            foreach ($line in [IO.File]::ReadAllLines($file.FullName)) {
                if ($line -match '^\s*(?:export\s+)?(VITE_[A-Za-z0-9_]+)\s*=') { [void]$viteNames.Add($Matches[1]) }
            }
        }
    }
    try {
        foreach ($name in $viteNames) { [Environment]::SetEnvironmentVariable($name, '__KAPSORA_RELEASE_UNSET__', 'Process') }
        [Environment]::SetEnvironmentVariable('NODE_ENV', 'production', 'Process')
        $pinned = [ordered]@{
            VITE_API_MOCK = 'false'; VITE_SINGLE_SIGN_IN = 'true'; VITE_API_BASE_URL = 'http://127.0.0.1:8080'
            VITE_BACKOFFICE_URL = '/'; VITE_PROVIDER_URL = '/portal/'; VITE_MEMBER_URL = '/uye/'
            VITE_PROVIDER_DEV_URL = 'http://127.0.0.1:5182'; VITE_MEMBER_DEV_URL = 'http://127.0.0.1:5183'; VITE_DEV_DOOR_PORT = '0'
        }
        foreach ($name in $pinned.Keys) { [Environment]::SetEnvironmentVariable($name, $pinned[$name], 'Process') }
        foreach ($app in $apps.Keys) {
            [Environment]::SetEnvironmentVariable('VITE_BASE_PATH', $apps[$app], 'Process')
            Invoke-Native 'pnpm' @('--filter', "@kapsora/$app", 'exec', 'tsc', '-p', 'tsconfig.json')
            $target = Join-Path $stage "web/$app"
            Invoke-Native 'pnpm' @('--filter', "@kapsora/$app", 'exec', 'vite', 'build', '--outDir', $target, '--emptyOutDir')
            $worker = Join-Path $target 'mockServiceWorker.js'
            if (Test-Path -LiteralPath $worker -PathType Leaf) { Remove-Item -LiteralPath $worker -Force }
        }
    } finally {
        foreach ($name in (@($viteNames) + @('VITE_API_MOCK', 'VITE_SINGLE_SIGN_IN', 'VITE_API_BASE_URL', 'VITE_BACKOFFICE_URL', 'VITE_PROVIDER_URL', 'VITE_MEMBER_URL', 'VITE_PROVIDER_DEV_URL', 'VITE_MEMBER_DEV_URL', 'VITE_DEV_DOOR_PORT', 'VITE_BASE_PATH'))) {
            [Environment]::SetEnvironmentVariable($name, $null, 'Process')
        }
        [Environment]::SetEnvironmentVariable('NODE_ENV', $null, 'Process')
        foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process') }
    }
}

function Invoke-CustomerTestRelease {
    if (-not $Version) { $Version = [datetime]::UtcNow.ToString('yyyyMMddTHHmmssZ') + '-' + [guid]::NewGuid().ToString('N').Substring(0, 8) }
    if ($Version -notmatch '^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$') { throw 'Version must be an archive-safe label.' }
    if (-not $OutputDirectory) { $OutputDirectory = Join-Path $repo 'dist/customer-test' }
    $outputFull = [IO.Path]::GetFullPath($OutputDirectory)
    $distRoot = [IO.Path]::GetFullPath((Join-Path $repo 'dist'))
    Assert-PlainOutputPath $distRoot $outputFull
    if (-not (Test-Path -LiteralPath $outputFull)) { [void](New-Item -ItemType Directory -Path $outputFull) }
    Assert-PlainOutputPath $distRoot $outputFull
    $archive = Join-Path $outputFull "kapsora-customer-test-$Version.tar.gz"
    $checksum = "$archive.sha256"
    if ((Test-Path -LiteralPath $archive) -or (Test-Path -LiteralPath $checksum)) { throw "Release $Version already exists." }
    $stage = Join-Path $outputFull ('.stage-' + [guid]::NewGuid().ToString('N'))
    $temporaryArchive = "$stage.tar.gz"
    $published = $false
    [void](New-Item -ItemType Directory -Path (Join-Path $stage 'bin') -Force)
    Assert-PlainOutputPath $distRoot $stage
    try {
        $before = Get-SourceSnapshot
        foreach ($bin in $bins) {
            $target = Join-Path $stage "bin/$bin"
            $prior = @{ GOOS = [Environment]::GetEnvironmentVariable('GOOS'); GOARCH = [Environment]::GetEnvironmentVariable('GOARCH'); CGO_ENABLED = [Environment]::GetEnvironmentVariable('CGO_ENABLED') }
            try {
                $env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
                Invoke-Native 'go' @('build', '-trimpath', '-ldflags=-s -w', '-o', $target, "./cmd/$bin")
            } finally { foreach ($key in $prior.Keys) { [Environment]::SetEnvironmentVariable($key, $prior[$key], 'Process') } }
        }
        Invoke-IsolatedWebBuild $stage
        foreach ($path in $deployFiles) {
            $destination = Join-Path $stage "deploy/$path"
            $parent = Split-Path -Parent $destination
            if (-not (Test-Path -LiteralPath $parent)) { [void](New-Item -ItemType Directory -Path $parent -Force) }
            Copy-Item -LiteralPath (Join-Path $repo "deploy/$path") -Destination $destination
        }
        Assert-ReleasePayload $stage
        $after = Get-SourceSnapshot
        if ($before.revision -ne $after.revision -or $before.sourceSha256 -ne $after.sourceSha256 -or
            ($before.status -join "`n") -ne ($after.status -join "`n")) { throw 'Release sources changed during build; package discarded.' }
        $manifest = [ordered]@{
            schema = 1; kind = 'customer-test'; version = $Version; builtAtUtc = [datetime]::UtcNow.ToString('o')
            source = $before
            build = [ordered]@{
                goos = 'linux'; goarch = 'amd64'; cgoEnabled = '0'; webMode = 'production'
                apiMock = 'false'; singleSignIn = 'true'; basePaths = $apps
                tools = [ordered]@{ go = (Get-ToolVersion 'go' @('version')); node = (Get-ToolVersion 'node' @('--version')); pnpm = (Get-ToolVersion 'pnpm' @('--version')) }
            }
            files = @(Get-ReleaseFileHashes $stage)
        }
        [IO.File]::WriteAllText((Join-Path $stage 'manifest.json'), ($manifest | ConvertTo-Json -Depth 12), [Text.UTF8Encoding]::new($false))
        Invoke-Native 'tar' @('-czf', $temporaryArchive, '-C', $stage, 'bin', 'web', 'deploy', 'manifest.json')
        $listed = @(& tar -tzf $temporaryArchive)
        if ($LASTEXITCODE -ne 0 -or @($listed | Where-Object { $_ -match '(^/|(^|/)\.\.(/|$))' }).Count -gt 0) { throw 'Archive validation failed.' }
        $expected = @('bin/api', 'bin/worker', 'bin/scheduler', 'bin/migrate', 'bin/seed', 'bin/keygen', 'web/backoffice/index.html', 'web/provider/index.html', 'web/member/index.html', 'deploy/install.sh', 'deploy/verify_customer_test_release.py', 'manifest.json')
        foreach ($path in $expected) { if ($listed -notcontains $path) { throw "Archive lacks $path" } }
        $digest = (Get-FileHash -LiteralPath $temporaryArchive -Algorithm SHA256).Hash.ToLowerInvariant()
        if ((Test-Path -LiteralPath $archive) -or (Test-Path -LiteralPath $checksum)) { throw "Release $Version already exists." }
        Move-Item -LiteralPath $temporaryArchive -Destination $archive -ErrorAction Stop
        $published = $true
        [IO.File]::WriteAllText($checksum, "$digest  $([IO.Path]::GetFileName($archive))`n", [Text.UTF8Encoding]::new($false))
        Write-Output ([pscustomobject]@{ Archive = $archive; Checksum = $checksum; Sha256 = $digest; SourceRevision = $before.revision; Dirty = $before.dirty; SourceSha256 = $before.sourceSha256 })
    } catch {
        if ($published) {
            if (Test-Path -LiteralPath $archive) { Remove-Item -LiteralPath $archive -Force }
            if (Test-Path -LiteralPath $checksum) { Remove-Item -LiteralPath $checksum -Force }
        }
        throw
    } finally {
        if (Test-Path -LiteralPath $temporaryArchive) { Remove-Item -LiteralPath $temporaryArchive -Force }
        $resolvedStage = [IO.Path]::GetFullPath($stage)
        if ($resolvedStage.StartsWith($outputFull + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase) -and
            [IO.Path]::GetFileName($resolvedStage).StartsWith('.stage-', [StringComparison]::Ordinal)) {
            Assert-PlainOutputPath $distRoot $resolvedStage
            if (Test-Path -LiteralPath $resolvedStage) { Remove-Item -LiteralPath $resolvedStage -Recurse -Force }
        }
    }
}

if ($FunctionsOnly) { return }
Invoke-CustomerTestRelease
