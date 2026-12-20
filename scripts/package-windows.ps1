param([Parameter(Mandatory=$true)][string]$Version, [Parameter(Mandatory=$true)][string]$Arch)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$bin = Join-Path $root 'bin'
$release = Join-Path $bin "release/asx-$Version-windows-$Arch.zip"
$files = @(
    (Join-Path $bin 'asx.exe'),
    (Join-Path $bin 'asx-app.exe'),
    (Join-Path $bin 'windows-package/Licenses.txt'),
    (Join-Path $root 'LICENSE'),
    (Join-Path $root 'THIRD_PARTY_NOTICES.md')
)
Compress-Archive -LiteralPath $files -DestinationPath $release -Force
$stream = [IO.File]::OpenRead($release)
$sha = [Security.Cryptography.SHA256]::Create()
try {
    $hash = [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-', '').ToLowerInvariant()
} finally {
    $sha.Dispose()
    $stream.Dispose()
}
[IO.File]::WriteAllText("$release.sha256", "$hash  $(Split-Path -Leaf $release)`n")
Write-Output $release
