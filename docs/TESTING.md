# Local tests for P4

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

## P4 checks with a compatible local portal

These are suggested checks. Record which ones ran, which used simulated replies and which require a real device or a second client.

* Use two disposable accounts to test invitations and both seats. Confirm that selecting a round or an offer leaves hosting and joining as separate actions.
* Try a single unrated game and a best-of-three. Check that the standings stay unchanged. Open **New friendly** from a confirmed game as each player. Check that opening and closing the draft sends nothing. After submitting once, verify that the sender is the guest and both players see the same new reservation. Simulate a dropped response and check for duplicate writes.
* Try a portal without support for unrated invitations. Verify that the client never falls back to a regular invitation. Check a pending regular invitation for the same pair separately.
* Post a request in one session, change it in another and try to withdraw the old version. With conditional updates enabled, the newer request must survive. Check the separate free play listing, renewal, withdrawal and expiry.
* Preview a profile, hide a section and save. Check the visitor view and try a conflicting change in another session. Return from a profile to a match while a report changes and check that the latest reports are shown.
* Change a report during a guest decision. Verify the stale decision is rejected by a compatible portal. Drop the response to a successful decision and check that refreshing the match does not repeat the write.
* Resume a tied best-of-three after a restart. Verify the game name, score and host before playing the deciding round. Check that a rematch creates a new series with the requested format.
* For a reserved BnG round, check that the Android pairing prompt closes after pairing. Keep code dialogs out of captures and logs. Record simulated pairing separately from a game played on Android.
* For regular Roper matches, compare identical clocks and differences of one, five and six seconds. With the same winner, direct guest confirmation should be available through five seconds. At six seconds, review the match card. Check a conflicting winner separately. Keep tournament checks separate.
* Confirm that missing permissions and unavailable portal features leave restricted actions unavailable. Use a local tournament fixture for assigned pairings.
