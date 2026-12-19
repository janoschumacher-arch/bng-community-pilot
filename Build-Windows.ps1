#Requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateNotNullOrEmpty()]
    [string]$Zig
)

$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT') { throw 'Run this script on Windows.' }


$core = Join-Path $PSScriptRoot 'pc-helper'
$desktop = Join-Path $core 'desktop'
$helper = Join-Path $core 'internal\dptransport\helper\bng-pregame.exe'
$output = Join-Path $desktop 'build\bin\BnG-Community-Pilot-0.2.85-P4.exe'

function Assert-CommunityExecutable {
    param([string]$File, [int]$Machine, [int]$Magic)
    if (!(Test-Path -LiteralPath $File -PathType Leaf)) { throw "Missing executable $File" }
    $reader = [IO.BinaryReader]::new([IO.File]::OpenRead($File))
    try {
        if ($reader.ReadUInt16() -ne 0x5a4d) { throw "Missing DOS header in $File" }
        $reader.BaseStream.Position = 60
        $offset = $reader.ReadUInt32()
        $reader.BaseStream.Position = $offset
        if ($offset -lt 64 -or $reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne $Machine) {
            throw "Unexpected PE architecture in $File"
        }
        $reader.BaseStream.Position = $offset + 22
        if (($reader.ReadUInt16() -band 0x2002) -ne 2 -or $reader.ReadUInt16() -ne $Magic) {
            throw "Unexpected PE executable type in $File"
        }
    } finally {
        $reader.Dispose()
    }
}

function New-CommunityZigHelper {
    param([string]$Compiler)
    $temp = (Get-Item -LiteralPath ([IO.Path]::GetTempPath())).FullName
    $name = 'bng-community-' + [guid]::NewGuid().ToString('N')
    $work = [IO.Path]::GetFullPath((Join-Path $temp $name))
    if ($work.StartsWith($PSScriptRoot + '\', [StringComparison]::OrdinalIgnoreCase)) {
        throw 'Set TEMP to a directory outside the source tree.'
    }
    $created = New-Item -ItemType Directory -Path $work
    try {
        $builder = Join-Path $core 'native\pregame\build-zig.ps1'
        $result = & $builder -Zig $Compiler -OutputDirectory (Join-Path $work 'output')
        Copy-Item -LiteralPath $result.Executable -Destination $helper -Force
        if ((Get-FileHash -LiteralPath $helper -Algorithm SHA256).Hash -cne $result.SHA256) {
            throw 'The copied helper differs from the Zig output.'
        }
    } finally {
        # Only remove the unique directory created by this invocation.
        $resolved = (Resolve-Path -LiteralPath $created.FullName).ProviderPath
        if ($resolved -eq $work -and (Split-Path -Path $resolved -Leaf) -ceq $name) {
            Remove-Item -LiteralPath $resolved -Recurse -Force
        }
    }
}

$go = (Get-Command go.exe -CommandType Application | Select-Object -First 1).Source
$node = (Get-Command node.exe -CommandType Application | Select-Object -First 1).Source
$wails = (Get-Command wails.exe -CommandType Application | Select-Object -First 1).Source
if ($Zig) { $Zig = (Get-Command -Name $Zig -CommandType Application | Select-Object -First 1).Source }

$saved = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED, $env:GOWORK, $env:GOTOOLCHAIN, $env:GOPROXY, $env:GONOPROXY
Push-Location -LiteralPath $core
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $env:GOWORK = 'off'
    $env:GOTOOLCHAIN = 'local'
    $env:GOPROXY = 'off'
    $env:GONOPROXY = 'none'

    $goVersion = & $go env GOVERSION
    if ($LASTEXITCODE -ne 0 -or $goVersion -cne 'go1.27.5') {
        throw 'Install Go 1.27.5.'
    }
    $nodeVersion = & $node --version
    if ($LASTEXITCODE -ne 0 -or $nodeVersion -cne 'v22.23.1') {
        throw 'Install Node.js 22.23.1.'
    }
    $wailsVersion = & $wails version
    if ($LASTEXITCODE -ne 0 -or (($wailsVersion -join "`n") -notmatch '(?m)^\s*v?2\.17\.0\s*$')) {
        throw 'Install Wails CLI v2.17.0.'
    }
    Write-Host "Building with $goVersion, Node.js $nodeVersion and Wails v2.17.0"

    New-CommunityZigHelper -Compiler $Zig
    Assert-CommunityExecutable -File $helper -Machine 0x014c -Magic 0x010b
    $helperHash = (Get-FileHash -LiteralPath $helper -Algorithm SHA256).Hash

    Set-Location -LiteralPath $desktop
    & $node scripts/portal-icon.cjs
    if ($LASTEXITCODE -ne 0) { throw 'Could not render the application icon.' }
    & $wails build -m -nosyncgomod -trimpath -skipbindings -ldflags '-buildid=' -webview2 browser -o BnG-Community-Pilot-0.2.85-P4.exe
    if ($LASTEXITCODE -ne 0) { throw 'Wails build failed.' }
    Assert-CommunityExecutable -File $output -Machine 0x8664 -Magic 0x020b
    if ((Get-FileHash -LiteralPath $helper -Algorithm SHA256).Hash -cne $helperHash) {
        throw 'The helper changed during the desktop build.'
    }
    [pscustomobject]@{
        Executable = $output
        SHA256 = (Get-FileHash -LiteralPath $output -Algorithm SHA256).Hash
        HelperSHA256 = $helperHash
    }
} finally {
    Pop-Location
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED, $env:GOWORK, $env:GOTOOLCHAIN, $env:GOPROXY, $env:GONOPROXY = $saved
}
