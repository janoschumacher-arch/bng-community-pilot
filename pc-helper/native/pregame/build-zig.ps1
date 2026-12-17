# Standalone Windows alternative to go generate. Zig 0.13.0 includes the
# MinGW headers, import libraries and C runtime. No installed game is used.
# Example from this directory:
#   .\build-zig.ps1 -OutputDirectory "$env:TEMP\pregame-check" -Zig C:\zig\zig.exe
# Use a fresh output directory per run. It includes private build caches.
# The helper is neither executed nor copied into the desktop application.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$OutputDirectory,
    [string]$Zig = 'zig.exe',
    [string]$Source = (Join-Path $PSScriptRoot 'main.c')
)

$ErrorActionPreference = 'Stop'
$compiler = (Get-Command -Name $Zig -CommandType Application -ErrorAction Stop).Source
$inputFile = Get-Item -LiteralPath $Source -ErrorAction Stop
if ($inputFile.PSIsContainer -or $inputFile.Extension -ine '.c') { throw 'Expected a C source file.' }
if (Test-Path -LiteralPath $OutputDirectory) { throw 'Use a new output directory for each build.' }
$dir = (New-Item -ItemType Directory -Path $OutputDirectory -ErrorAction Stop).FullName
$work = (New-Item -ItemType Directory -Path (Join-Path $dir 'build')).FullName
$result = Join-Path $dir 'bng-pregame.exe'
$sourceHash = (Get-FileHash -LiteralPath $inputFile.FullName -Algorithm SHA256).Hash
Copy-Item -LiteralPath $inputFile.FullName -Destination (Join-Path $work 'main.c')

$saved = $env:TEMP, $env:TMP, $env:ZIG_GLOBAL_CACHE_DIR, $env:ZIG_LOCAL_CACHE_DIR, $env:SOURCE_DATE_EPOCH
Push-Location -LiteralPath $work
try {
    $env:TEMP = (New-Item -ItemType Directory -Path 'temp').FullName
    $env:TMP = $env:TEMP
    $env:ZIG_GLOBAL_CACHE_DIR = Join-Path $work 'global'
    $env:ZIG_LOCAL_CACHE_DIR = Join-Path $work 'local'
    $env:SOURCE_DATE_EPOCH = '0'
    $version = & $compiler version
    if ($LASTEXITCODE -ne 0 -or $version -cne '0.13.0') { throw 'This build was verified with Zig 0.13.0.' }
    if ((Get-FileHash -LiteralPath 'main.c' -Algorithm SHA256).Hash -cne $sourceHash) { throw 'Source changed during copy.' }

    $node = (Get-Command node.exe -CommandType Application -ErrorAction Stop | Select-Object -First 1).Source
    $metadata = Join-Path $PSScriptRoot '../../desktop/wails.json'
    & $node (Join-Path $PSScriptRoot 'version-resource.cjs') $metadata (Join-Path $work 'version.res')
    if ($LASTEXITCODE -ne 0) { throw 'Version resource generation failed.' }

    # Let main.c select the Windows API level instead of redefining Zig's
    # built-in value. Zig does not accept GCC's --no-insert-timestamp.
    if ($env:BNG_ZIG_RUNTIME_DIR) {
        # Offline Windows build. Only the compiler's CRT, runtime and import
        # libraries may be cached. Always compile the checked-in C source.
        $runtime = (Resolve-Path -LiteralPath $env:BNG_ZIG_RUNTIME_DIR).ProviderPath
        $inputs = @()
        foreach ($line in [IO.File]::ReadAllLines((Join-Path $PSScriptRoot 'zig-runtime.sha256'))) {
            if ($line -cnotmatch '^([a-f0-9]{64})  ([a-z0-9_-]+\.(?:lib|obj))$') { throw 'Invalid SDK manifest.' }
            $expected = $Matches[1]
            $filename = $Matches[2]
            $sourcePath = Join-Path $runtime $filename
            $copyPath = Join-Path $work $filename
            [IO.File]::Copy($sourcePath,$copyPath,$false)
            if ((Get-FileHash -LiteralPath $copyPath -Algorithm SHA256).Hash -ne $expected) {
                throw "Zig runtime input mismatch: $filename"
            }
            $inputs += $copyPath
        }
        if ($inputs.Count -ne 25) { throw 'Incomplete SDK manifest.' }
        # cc1 arguments from the Zig 0.13.0 verbose driver trace, with
        # machine-specific input, output and cache paths removed.
        $flags = [IO.File]::ReadAllLines((Join-Path $PSScriptRoot 'zig-cc1.txt'))
        if ($flags.Length -ne 2 -or ($flags -cmatch '[^A-Za-z0-9 _.,+=/\-]')) { throw 'Invalid compiler flags.' }
        $cc1 = $flags[0].Split(' ')
        $options = $flags[1].Split(' ')
        $lib = Join-Path (Split-Path $compiler -Parent) 'lib'
        & $compiler clang @cc1 -nostdsysteminc -nobuiltininc -isystem "$lib/include" -isystem "$lib/libc/include/any-windows-any" @options -o main.obj -x c main.c
        if ($LASTEXITCODE -ne 0) { throw 'Clang compilation failed.' }
        & $compiler lld-link -ERRORLIMIT:0 -NOLOGO -OPT:lldlto=2 -STACK:16777216 -BASE:4194304 -MACHINE:X86 -INCLUDE:__tls_index -OUT:bng-pregame.exe -IMPLIB:main.lib main.obj version.res -lldmingw -ALTERNATENAME:__image_base__=___ImageBase @inputs
        if ($LASTEXITCODE -ne 0) { throw 'LLD link failed.' }
    } else {
        & $compiler cc -target x86-windows-gnu -U_WIN32_WINNT -D_UCRT -Wall -Wextra -Werror -std=c11 -Os -s -fstack-protector-strong main.c version.res -o bng-pregame.exe -lole32 -ldplayx
        if ($LASTEXITCODE -ne 0) { throw 'Zig compilation failed.' }
    }

    # Check the actual PE rather than assuming that linker defaults survived.
    $file = Join-Path $work 'bng-pregame.exe'
    $bytes = [IO.File]::ReadAllBytes($file)
    $pe = [BitConverter]::ToInt32($bytes, 60)
    $opt = $pe + 24
    if ([BitConverter]::ToUInt16($bytes, 0) -ne 0x5a4d -or
        $pe -lt 64 -or $opt + 224 -gt $bytes.Length -or
        [BitConverter]::ToUInt32($bytes, $pe) -ne 0x4550 -or
        [BitConverter]::ToUInt16($bytes, $pe + 4) -ne 0x014c -or
        [BitConverter]::ToUInt32($bytes, $pe + 8) -ne 0 -or
        [BitConverter]::ToUInt16($bytes, $pe + 20) -ne 224 -or
        ([BitConverter]::ToUInt16($bytes, $pe + 22) -band 0x2003) -ne 2 -or
        [BitConverter]::ToUInt16($bytes, $opt) -ne 0x010b -or
        [BitConverter]::ToUInt16($bytes, $opt + 68) -ne 3) {
        throw 'Expected an i386 PE32 console executable with a zero timestamp.'
    }
    # DYNAMIC_BASE, NX_COMPAT, TERMINAL_SERVER_AWARE and base relocations.
    $flags = [BitConverter]::ToUInt16($bytes, $opt + 70)
    if (($flags -band 0x8140) -ne 0x8140 -or
        [BitConverter]::ToUInt32($bytes, $opt + 92) -lt 6 -or
        [BitConverter]::ToUInt32($bytes, $opt + 136) -eq 0 -or
        [BitConverter]::ToUInt32($bytes, $opt + 140) -lt 8) {
        throw 'Missing PE protections or base relocations.'
    }
    [IO.File]::Copy($file, $result, $false)
    [pscustomobject]@{
        Executable = $result
        SHA256 = (Get-FileHash -LiteralPath $result -Algorithm SHA256).Hash
        SourceSHA256 = $sourceHash
        Zig = $version
        Architecture = 'PE32 i386'
        DllCharacteristics = '0x{0:X4}' -f $flags
    }
} finally {
    Pop-Location
    $env:TEMP, $env:TMP, $env:ZIG_GLOBAL_CACHE_DIR, $env:ZIG_LOCAL_CACHE_DIR, $env:SOURCE_DATE_EPOCH = $saved
}
