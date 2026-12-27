# Bundle Linux runtimes for SSH installation without requiring Go on the host.
$ErrorActionPreference = 'Stop'
$oldOS, $oldArch, $oldCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
try {
    $env:GOOS = 'linux'
    $env:CGO_ENABLED = '0'
    New-Item -ItemType Directory -Force -Path "$PSScriptRoot/build" | Out-Null
    foreach ($arch in 'arm64','amd64') {
        $env:GOARCH = $arch
        $file = "$PSScriptRoot/build/orvix-linux-$arch"
        $target = "$PSScriptRoot/cmd/orvix/deploy/runtime/$arch.gz"
        & "$PSScriptRoot/.tools/go/bin/go.exe" build -trimpath -ldflags '-s -w' -o $file ./cmd/orvix
        if ($LASTEXITCODE) { throw "Linux $arch build failed" }
        $source = [IO.File]::OpenRead($file)
        try {
            $output = [IO.File]::Create($target)
            try {
                $zip = [IO.Compression.GZipStream]::new($output,[IO.Compression.CompressionLevel]::Fastest)
                try { $source.CopyTo($zip) } finally { $zip.Dispose() }
            } finally { $output.Dispose() }
        } finally { $source.Dispose() }
    }
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $oldOS, $oldArch, $oldCGO
}
