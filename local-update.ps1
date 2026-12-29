# Build locally. Only initialize the running copy on first use.
$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath (Join-Path $PSScriptRoot 'workbench')
try {
    node.exe local-build.cjs
    if ($LASTEXITCODE) { throw 'Workbench build failed' }
    Set-Location -LiteralPath $PSScriptRoot
    $components = & "$PSScriptRoot/pack-remote.ps1" -ReuseComponents
    & .\.tools\go\bin\go.exe build -trimpath -ldflags "-s -w -H windowsgui $components" -o build/Orvix.exe .
    if ($LASTEXITCODE) { throw 'Build failed. If build/Orvix.exe is running, exit it and retry.' }
    $run = 'build/run/Orvix.exe'
    if (!(Test-Path -LiteralPath $run)) {
        New-Item -ItemType Directory -Force -Path build/run | Out-Null
        Copy-Item -LiteralPath build/Orvix.exe -Destination $run
        Write-Output "Ready to launch: $PSScriptRoot/$run"
    } else {
        Write-Output 'Build ready. Restart and update from Orvix settings.'
    }
} finally {
    Pop-Location
}
