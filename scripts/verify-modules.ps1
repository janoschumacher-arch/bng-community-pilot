#Requires -Version 7.4
$ErrorActionPreference='Stop'
$repo=Split-Path -Parent $PSScriptRoot
$desktop=Join-Path $repo 'pc-helper/desktop'
$dir=Join-Path ([IO.Path]::GetTempPath()) ('bng-module-check-'+[guid]::NewGuid().ToString('N'))
[void][IO.Directory]::CreateDirectory($dir)
Push-Location $desktop
try {
    $modules=@(& go list -m -f '{{if not .Main}}{{if not .Replace}}{{.Path}} {{.Version}}{{end}}{{end}}' all | Where-Object {$_.Trim()})
    if($LASTEXITCODE -or !$modules.Count){throw 'Unable to resolve external dependencies.'}
    foreach($line in $modules){
        if($line -cnotmatch '^[A-Za-z0-9.!~_+/-]+ v[0-9][A-Za-z0-9.+-]*$'){throw 'Invalid module entry.'}
    }
    $utf=[Text.UTF8Encoding]::new($false)
    [IO.File]::WriteAllText("$dir/go.mod",(@('module bngpilot/dependencyverification','go 1.26.0','require (')+$modules+@(')') -join "`n")+"`n",$utf)
    Copy-Item -LiteralPath "$desktop/go.sum" -Destination "$dir/go.sum"
    Set-Location $dir
    & go mod verify
    if($LASTEXITCODE){throw 'External dependency integrity check failed.'}
    Write-Output "Verified $($modules.Count) external modules. Local source is bound by its Git commit."
} finally {Pop-Location}
