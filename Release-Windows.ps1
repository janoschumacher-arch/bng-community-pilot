#Requires -Version 7.4
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Zig,
    [Parameter(Mandatory)][string]$Destination,
    [Parameter(Mandatory)][ValidatePattern('^[0-9a-f]{40}$')][string]$Commit
)
$ErrorActionPreference = 'Stop'
$base = 'BnG-Community-Pilot-0.2.85-P4-windows-x64'
$tag = 'v0.2.85-community.pilot.4'
$utf = [Text.UTF8Encoding]::new($false)
if (Test-Path -LiteralPath $Destination) { throw 'Choose a new output directory.' }
$root = (New-Item -ItemType Directory -Path $Destination).FullName
$work = (New-Item -ItemType Directory -Path "$root/source").FullName
$stage = (New-Item -ItemType Directory -Path "$root/package").FullName
$sha = & git -C $PSScriptRoot rev-parse HEAD
if ($LASTEXITCODE -or $sha -cne $Commit) { throw 'Expected the approved commit at HEAD.' }
if (& git -C $PSScriptRoot status --porcelain --untracked-files=no) { throw 'Commit all tracked changes before building.' }
if ($LASTEXITCODE) { throw 'Unable to check repository status.' }
& git -C $PSScriptRoot archive --format=zip -o "$root/source.zip" $Commit
if ($LASTEXITCODE) { throw 'Source archive failed.' }
[IO.Compression.ZipFile]::ExtractToDirectory("$root/source.zip",$work)
$build = & "$work/Build-Windows.ps1" -Zig $Zig | Select-Object -Last 1
if (!$build.Executable -or !$build.HelperSHA256) { throw 'No build result.' }
$exe = Split-Path -Leaf $build.Executable
Copy-Item -LiteralPath $build.Executable -Destination "$stage/$exe"
foreach ($file in 'README.md','LICENSE','THIRD-PARTY-NOTICES.txt','SECURITY.md','RELEASE-NOTES.md','docs/PLAYER-GUIDE.md','docs/BUILDING.md','docs/TESTING.md','docs/PRIVACY.md','docs/UNINSTALL.md','docs/CODE_SIGNING_POLICY.md') {
    $dest = Join-Path $stage $file
    [void][IO.Directory]::CreateDirectory((Split-Path $dest -Parent))
    Copy-Item -LiteralPath (Join-Path $work $file) -Destination $dest
}
foreach ($file in 'OFL-Bangers.txt','OFL-Nunito.txt','METADATA-Bangers.txt','METADATA-Nunito.txt') {
    Copy-Item -LiteralPath "$work/pc-helper/desktop/frontend/dist/assets/$file" -Destination $stage
}
[IO.File]::WriteAllText("$stage/SOURCE.txt","BnG Community · Pilot 0.2.85 · P4`n$tag`nhttps://github.com/janoschumacher-arch/bng-community-pilot/tree/$Commit`nEmbedded bng-pregame.exe SHA-256 $($build.HelperSHA256)`n",$utf)
function Write-CommunityShortcut([string]$Destination,[string]$Executable) {
    # MS-SHLLINK. Explorer needs an IDList before it tries the relative
    # name. Use a non-creatable placeholder and no local file identities,
    # arguments, working directory or machine-specific tracking records.
    $folder = '<portable>'
    $blk=[IO.MemoryStream]::new()
    $w=[IO.BinaryWriter]::new($blk)
    $w.Write([Convert]::FromHexString('14001F50E04FD020EA3A6910A2D808002B30309D19002F433A5C00000000000000000000000000000000000000'))
    foreach($item in @($folder,$Executable)){
     if(!$item){continue}
     $dir=$item -eq $folder
     $encoded=[Text.Encoding]::ASCII.GetBytes($item)
     $size=14+$encoded.Length+1
     $w.Write([uint16]($size+($size%2)))
     $w.Write([uint16](50-[int]$dir))
     $w.Write([long]0)
     $w.Write([uint16](32-16*[int]$dir))
     $w.Write($encoded)
     $w.Write([byte]0)
     if($size%2){$w.Write([byte]0)}
    }
    $w.Write([uint16]0)
    $id=$blk.ToArray()
    $w.Dispose()

    $stream = [IO.BinaryWriter]::new([IO.File]::Open($Destination,[IO.FileMode]::CreateNew))
    try {
        $stream.Write([int]76)
        $stream.Write(([guid]'00021401-0000-0000-c000-000000000046').ToByteArray())
        $stream.Write([int]0x89)
        $stream.Write([int]32)
        $stream.Write([byte[]]::new(32))
        $stream.Write([int]1)
        $stream.Write([byte[]]::new(12))
        $stream.Write([uint16]$id.Length)
        $stream.Write($id)
        $relative = '.\' + $Executable
        $stream.Write([uint16]$relative.Length)
        $stream.Write([Text.Encoding]::Unicode.GetBytes($relative))
        $stream.Write([int]0)
    } finally { $stream.Dispose() }
}
Write-CommunityShortcut "$stage/Play BnG Community Pilot 0.2.85 P4.lnk" $exe
function Get-PackageNames {
    [string[]]$names = Get-ChildItem -LiteralPath $stage -File -Recurse | ForEach-Object { [IO.Path]::GetRelativePath($stage,$_.FullName).Replace('\','/') }
    [Array]::Sort($names,[StringComparer]::Ordinal)
    $names
}
$checksums = foreach ($name in Get-PackageNames) {
    (Get-FileHash -LiteralPath "$stage/$name" -Algorithm SHA256).Hash.ToLowerInvariant() + "  $name"
}
[IO.File]::WriteAllText("$stage/SHA256SUMS.txt",($checksums -join "`n") + "`n",$utf)
$path = "$root/$base.zip"
$node=(Get-Command node.exe -CommandType Application | Select-Object -First 1).Source
& $node (Join-Path $work 'scripts/package.cjs') $stage $base $path
if($LASTEXITCODE){throw 'Deterministic ZIP failed.'}
$hash = (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant()
[IO.File]::WriteAllText("$path.sha256","$hash  $base.zip`n",$utf)
[pscustomobject]@{ Commit = $Commit; ZIP = $path; Bytes = (Get-Item -LiteralPath $path).Length; SHA256 = $hash; ExeSHA256 = $build.SHA256; HelperSHA256 = $build.HelperSHA256 }
