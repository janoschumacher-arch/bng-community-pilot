# Local tests for P2

Use Windows x64 and the [build toolchain](BUILDING.md). Run tests in a temporary checkout. Only synthetic data and loopback services belong in these tests. Never start the EXE without --local during testing. The normal startup test intercepts Wails before network access.

```powershell
$env:CGO_ENABLED = '0'
$env:GOWORK = 'off'
$env:GOPROXY = 'off'
Push-Location pc-helper
go test -count=1 -mod=readonly ./...
go vet -mod=readonly ./...
Set-Location desktop
go test -count=1 -mod=readonly ./...
go vet -mod=readonly ./...
Set-Location frontend
node --test --test-concurrency=1 "tests/*.test.cjs"
Pop-Location
```

After a clean build, run the core tests in its exported pc-helper tree with BNG_AUDIT_HELPER_SHA256 set to the verified helper digest for the native IPC checks. The portal contract integration is opt-in. From pc-helper/desktop run `node ../../fixture/portal-contract.cjs <trusted-local-portal-source>` with a compatible Node.js portal checkout. The harness creates an isolated SQLite database, checks anonymous denial and records only route names. It tests sign-in, restoration and local sign-out on 127.0.0.1. No portal code, credentials or database are distributed.

For manual offline use, run `node fixture/native-lobby-server.cjs` from the source tree and launch the built EXE with **--local**. Check the loopback address before proceeding. Only a decimal BNG_COMMUNITY_PORT can select another port on 127.0.0.1. The default is 8788. Test sessions, browser data and reports live under a separate Local-&lt;port&gt; profile. Clear test settings before normal use. Legacy switches are rejected.

Exercise all languages, offline retry, diagnostics preview, export cancellation, local deletion and unavailable storage. A full round requires a trusted local game copy, local lobby, isolated relay and two participants. Never use public servers for automated checks. Local loopback results cannot establish connectivity between independent PCs. See the exact release report for scanner versions, failures, skipped tests and limits.
