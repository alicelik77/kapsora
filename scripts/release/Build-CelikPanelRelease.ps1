param(
    [string]$VersionTag = ([datetime]::UtcNow.ToString('yyyyMMddTHHmmssZ')),
    [switch]$PrepareWebOnly
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
# Reuse the release build that isolates VITE settings and excludes the mock worker.
. (Join-Path $PSScriptRoot 'Build-CustomerTestRelease.ps1') -FunctionsOnly

if ($VersionTag -notmatch '^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$') { throw 'Invalid release version.' }
$panelOutput = Join-Path $repo "dist/celikpanel/$VersionTag"
$panelAssets = Join-Path $repo 'internal/app/server/assets'
Assert-PlainOutputPath (Join-Path $repo 'dist') $panelOutput
Assert-PlainOutputPath (Join-Path $repo 'internal/app/server') $panelAssets
if (Test-Path -LiteralPath $panelOutput) { throw "Release directory already exists: $panelOutput" }
[void](New-Item -ItemType Directory -Path $panelOutput -Force)
$panelBefore = Get-SourceSnapshot
Invoke-IsolatedWebBuild $panelOutput

foreach ($panelApp in @('backoffice', 'provider', 'member')) {
    $panelSource = Join-Path $panelOutput "web/$panelApp"
    $panelDestination = Join-Path $panelAssets $panelApp
    if (-not (Test-Path -LiteralPath (Join-Path $panelSource 'index.html') -PathType Leaf)) { throw "Missing $panelApp index." }
    foreach ($panelItem in (Get-ChildItem -LiteralPath $panelSource -Recurse -Force)) {
        if (($panelItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0 -or
            $panelItem.Name -match '^\.env|\.(pem|key|p12|pfx|sql|db|dump)$' -or
            $panelItem.Name -eq 'mockServiceWorker.js') { throw "Unsafe web payload: $($panelItem.FullName)" }
    }
    # Only the generated, named app subdirectory may be replaced, never its parent.
    Assert-PlainOutputPath $panelAssets $panelDestination
    if (Test-Path -LiteralPath $panelDestination) {
        foreach ($panelItem in (Get-ChildItem -LiteralPath $panelDestination -Recurse -Force)) {
            if (($panelItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { throw 'Embedded assets contain a reparse point.' }
        }
        Remove-Item -LiteralPath $panelDestination -Recurse -Force
    }
    [void](New-Item -ItemType Directory -Path $panelAssets -Force)
    Copy-Item -LiteralPath $panelSource -Destination $panelDestination -Recurse
}
if ($PrepareWebOnly) {
    Write-Output "Prepared production embedded assets at $panelAssets; no server binary built."
    return
}

$panelBinary = Join-Path $panelOutput 'server'
$panelPrior = @{}
foreach ($panelKey in @('GOOS','GOARCH','CGO_ENABLED')) { $panelPrior[$panelKey] = [Environment]::GetEnvironmentVariable($panelKey, 'Process') }
try {
    $env:GOOS = 'linux'; $env:GOARCH = 'amd64'; $env:CGO_ENABLED = '0'
    Invoke-Native 'go' @('build', '-trimpath', '-ldflags=-s -w', '-o', $panelBinary, '.')
} finally {
    foreach ($panelKey in $panelPrior.Keys) { [Environment]::SetEnvironmentVariable($panelKey, $panelPrior[$panelKey], 'Process') }
}
Assert-LinuxAmd64Elf $panelBinary
$panelAfter = Get-SourceSnapshot
if ($panelBefore.revision -ne $panelAfter.revision -or $panelBefore.sourceSha256 -ne $panelAfter.sourceSha256) {
    throw 'Source changed during build. This output must not be deployed; rebuild under a new version.'
}
$panelPayload = @()
foreach ($panelFile in (Get-ChildItem -LiteralPath (Join-Path $panelOutput 'web') -Recurse -File | Sort-Object FullName)) {
    $panelPayload += [ordered]@{
        path = $panelFile.FullName.Substring($panelOutput.Length + 1).Replace('\','/')
        bytes = $panelFile.Length
        sha256 = (Get-FileHash -LiteralPath $panelFile.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}
$panelReceipt = [ordered]@{
    kind = 'celikpanel-single-binary'; version = $VersionTag; builtAtUtc = [datetime]::UtcNow.ToString('o')
    source = $panelBefore
    build = [ordered]@{ goos = 'linux'; goarch = 'amd64'; cgoEnabled = '0'; embeddedWeb = $true; apiMock = 'false'; basePaths = $apps }
    server = [ordered]@{ bytes = (Get-Item -LiteralPath $panelBinary).Length; sha256 = (Get-FileHash -LiteralPath $panelBinary -Algorithm SHA256).Hash.ToLowerInvariant() }
    web = $panelPayload
    activated = $false
}
[IO.File]::WriteAllText((Join-Path $panelOutput 'manifest.json'), ($panelReceipt | ConvertTo-Json -Depth 12), [Text.UTF8Encoding]::new($false))
[IO.File]::WriteAllText((Join-Path $panelOutput 'server.sha256'), "$($panelReceipt.server.sha256)  server`n", [Text.UTF8Encoding]::new($false))

# Deliver the complete application sources, including generated web assets so
# the documented root `go build ... -o server .` works after extraction.
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$panelSourceArchive = Join-Path $panelOutput 'source.zip'
$panelSourcePaths = @(& git -C $repo -c core.quotePath=false ls-files --cached --others --exclude-standard -- api cmd db deploy internal pkg web scripts/release main.go go.mod go.sum package.json pnpm-lock.yaml pnpm-workspace.yaml)
if ($LASTEXITCODE -ne 0) { throw 'Cannot enumerate source archive.' }
$panelSourceEntries = @{}
foreach ($panelRelative in ($panelSourcePaths | Sort-Object -Unique)) {
    if (-not (Test-ReleaseSourcePath $panelRelative)) { continue }
    $panelSourceFile = Join-Path $repo $panelRelative
    if (-not (Test-Path -LiteralPath $panelSourceFile -PathType Leaf)) { continue }
    $panelSourceItem = Get-Item -LiteralPath $panelSourceFile -Force
    if (($panelSourceItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0 -or
        $panelRelative -match '\.(pem|key|p12|pfx|env|dump|sqlite|db)$' -or
        $panelSourceItem.Name -in @('credentials.json','accounts.json')) { throw "Unsafe source archive entry: $panelRelative" }
    $panelSourceEntries[$panelRelative.Replace('\','/')] = $panelSourceFile
}
foreach ($panelApp in @('backoffice','provider','member')) {
    foreach ($panelAsset in (Get-ChildItem -LiteralPath (Join-Path $panelAssets $panelApp) -Recurse -File)) {
        $panelRelative = $panelAsset.FullName.Substring($repo.Length + 1).Replace('\','/')
        $panelSourceEntries[$panelRelative] = $panelAsset.FullName
    }
}
foreach ($panelDoc in @('docs/runbooks/deploy-celikpanel.md', 'README.md', 'Makefile', 'sqlc.yaml', 'vitest.config.ts', 'eslint.config.js', '.npmrc', '.prettierrc', '.prettierignore', '.gitignore')) {
    if (Test-Path -LiteralPath (Join-Path $repo $panelDoc) -PathType Leaf) { $panelSourceEntries[$panelDoc] = Join-Path $repo $panelDoc }
}
$panelArchiveStream = [IO.File]::Open($panelSourceArchive, [IO.FileMode]::CreateNew)
$panelZip = [IO.Compression.ZipArchive]::new($panelArchiveStream, [IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($panelEntry in ($panelSourceEntries.Keys | Sort-Object)) {
        [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($panelZip, $panelSourceEntries[$panelEntry], $panelEntry, [IO.Compression.CompressionLevel]::Optimal)
    }
} finally { $panelZip.Dispose(); $panelArchiveStream.Dispose() }
$panelSourceHash = (Get-FileHash -LiteralPath $panelSourceArchive -Algorithm SHA256).Hash.ToLowerInvariant()
[IO.File]::WriteAllText((Join-Path $panelOutput 'source.zip.sha256'), "$panelSourceHash  source.zip`n", [Text.UTF8Encoding]::new($false))
$panelPackaged = Get-SourceSnapshot
if ($panelAfter.sourceSha256 -ne $panelPackaged.sourceSha256) {
    throw 'Source changed while packaging. This output must not be deployed; rebuild under a new version.'
}
Write-Output ([pscustomobject]@{ Server = $panelBinary; Sources = $panelSourceArchive; Manifest = (Join-Path $panelOutput 'manifest.json'); Sha256 = $panelReceipt.server.sha256 })
