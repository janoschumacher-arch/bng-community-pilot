# Build the Windows pilot 0.2.85 P4

The release comes from the Git commit identified in SOURCE.txt. Use Windows x64, PowerShell 7.4 or later, Git, Go 1.27.5, Wails CLI v2.17.0, Node.js 22.23.1, playwright-core 1.65.0 with its Chromium build 1254 (158.0.8127.88), and Zig 0.13.0 for Windows x64. The Go modules and sums in pc-helper and pc-helper/desktop constrain library versions. The game and an account are unnecessary.

Prepare a clean checkout and fetch tools from trusted sources. From the source root, populate the caches on a connected build machine.

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0
Push-Location pc-helper/desktop
go mod download
Pop-Location
./scripts/verify-modules.ps1
npm.cmd install --no-save --package-lock=false --ignore-scripts playwright-core@1.65.0
node node_modules/playwright-core/cli.js install chromium
$env:BNG_TEST_PLAYWRIGHT = (Resolve-Path node_modules/playwright-core).Path
```

Make go, node, wails and zig.exe available on PATH. For browser tests set BNG_TEST_CHROME to the absolute Chromium path, for example the value returned by require('playwright-core').chromium.executablePath(). Compilation itself does not launch a browser. Start a new build in a short path outside the checkout. TEMP must also be outside that checkout. Set a fresh GOCACHE for each clean comparison.

```powershell
$commit = git rev-parse HEAD
$env:GOCACHE = Join-Path $env:TEMP ([guid]::NewGuid().ToString())
$out = Join-Path $env:TEMP ([guid]::NewGuid().ToString())
./Release-Windows.ps1 -Zig zig.exe -Commit $commit -Destination $out
```

Release-Windows.ps1 checks the requested commit, exports it with git archive and runs Build-Windows.ps1 there. Each build compiles pc-helper/native/pregame/main.c for x86 Windows via build-zig.ps1 with isolated caches. The script checks the PE architecture, protections, timestamp and copied digest. The reviewed PNG rasterization of the project's SVG icon is versioned and hash-checked, so host graphics rendering cannot change the executable. Wails builds the x64 application with embedded helper, trimmed source paths, an empty build ID and Go downloads disabled. The ZIP uses fixed entry order and timestamps. Do not ship the work directory, compiler caches or a prebuilt helper.

The current build is unsigned. If signing is introduced, sign before hashing and packaging, then repeat verification and attestation. Compare two clean builds at the helper, EXE and ZIP levels. Record tool, OS and archive differences if digests diverge.

## Offline Zig runtime option

The normal build starts with an empty Zig cache. On Windows hosts where Zig's cache writer fails, the same compiler can invoke its Clang frontend and LLD linker separately. The P2 candidate used this path. It always compiles main.c. A prebuilt helper or main.obj cannot be supplied.

Prepare the runtime files on a trusted machine by running pc-helper/native/pregame/build-zig.ps1 with Zig 0.13.0 and a new output directory. From its build/global/o subdirectories, copy only the 25 named Zig runtime and import inputs listed in pc-helper/native/pregame/zig-runtime.sha256 into a flat SDK directory. Match each digest, including crt2.obj. Set BNG_ZIG_RUNTIME_DIR to its absolute path in the build shell. The build checks each copy against that manifest and uses the arguments recorded in zig-cc1.txt. Since P2, the helper's Windows version resource comes from the same wails.json as the desktop, using Node.js and version-resource.cjs. For P4, check that both report product version `0.2.85.4`. Check the actual helper hash in the release record. Close the build shell before normal use.

## Release integrity

The GitHub-hosted workflows build and test this public snapshot and produce build
attestations for the ZIP and both executable images. The ZIP packager uses the
pinned Node.js zlib build, fixed times and sorted entries. A workflow does not
publish the release. The maintainer verifies the resulting files before selecting
them as release assets. GitHub attestations identify the build and its source.
The P4 client and helper are unsigned. See [Code signing policy](CODE_SIGNING_POLICY.md).

Once a release is published, verify it and the local download with a current
GitHub CLI.

```powershell
gh release verify v0.2.85-community.pilot.4 --repo janoschumacher-arch/bng-community-pilot
gh release verify-asset v0.2.85-community.pilot.4 ./BnG-Community-Pilot-0.2.85-P4-windows-x64.zip --repo janoschumacher-arch/bng-community-pilot
gh attestation verify ./BnG-Community-Pilot-0.2.85-P4-windows-x64.zip --repo janoschumacher-arch/bng-community-pilot
```

Compare the repository, source commit and workflow with the release record.
The portal mirrors the exact GitHub ZIP without rebuilding or repackaging.
