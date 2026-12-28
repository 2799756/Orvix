param([string]$ReleaseTag)
$ErrorActionPreference = 'Stop'
function Compress-OrvixComponent([string]$file, [string]$target) {
    $source = [IO.File]::OpenRead($file)
    try {
        $output = [IO.File]::Create("$target.tmp")
        try {
            $zip = [IO.Compression.GZipStream]::new($output,[IO.Compression.CompressionLevel]::Optimal)
            try { $source.CopyTo($zip) } finally { $zip.Dispose() }
        } finally { $output.Dispose() }
    } finally { $source.Dispose() }
    Move-Item -LiteralPath "$target.tmp" -Destination $target -Force
}
Push-Location $PSScriptRoot
$oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
try {
    $go = "$PSScriptRoot/.tools/go/bin/go.exe"
    $dir = "$PSScriptRoot/build/components"
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    $env:GOOS = 'linux'
    $env:GOARCH = 'arm64'
    $env:CGO_ENABLED = '0'
    $file = "$PSScriptRoot/build/orvix-linux-arm64"
    $linux = "$dir/orvix-linux-arm64.gz"
    & $go build -trimpath -buildvcs=false -ldflags '-s -w' -o $file ./cmd/orvix
    if ($LASTEXITCODE) { throw 'Linux ARM64 build failed' }
    Compress-OrvixComponent $file $linux
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
    $arch = & $go env GOARCH
    $tail = "$PSScriptRoot/build/orvix-tail-windows-$arch.exe"
    $packedTail = "$dir/orvix-tail-windows-$arch.exe.gz"
    & $go build -trimpath -buildvcs=false -ldflags '-s -w' -o $tail ./cmd/orvix-tail
    if ($LASTEXITCODE) { throw 'Tailscale component build failed' }
    Compress-OrvixComponent $tail $packedTail
    $linuxHash = (Get-FileHash -LiteralPath $linux).Hash.ToLowerInvariant()
    $tailHash = (Get-FileHash -LiteralPath $tail).Hash.ToLowerInvariant()
    if (!$ReleaseTag) { $ReleaseTag = "components-$($linuxHash.Substring(0,12))-$($tailHash.Substring(0,12))" }
    if ($ReleaseTag -cnotmatch '^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$') { throw 'Invalid release tag' }
    Write-Host "GitHub Releases: 2799756/Orvix tag $ReleaseTag | $linux | $packedTail"
    return "-X main.componentTag=$ReleaseTag -X main.linuxHash=$linuxHash -X main.tailHash=$tailHash"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
    Pop-Location
}
