# BnG Community · Pilot 0.2.85 · P4

A Windows x64 network client for players with their own compatible installation of Worms 2. The pilot connects to the [community portal](https://worms2.jajobeja.cloud). Joining Frag-Net or 333networks is a separate choice. A portal account is not required for lobby chat.

P4 lets you [invite a friend to an unrated match](docs/PLAYER-GUIDE.md#play-an-unrated-friendly), [post a request](docs/PLAYER-GUIDE.md#find-an-opponent) or [resume a league series](docs/PLAYER-GUIDE.md#continue-a-series-or-request-a-rematch). You can open a player's profile from a match, return to the latest reports and review the result. Available actions depend on the portal, your account and the current round.

## Start playing

1. Compare the downloaded ZIP with the SHA-256 published for this exact build. In PowerShell use `Get-FileHash -Algorithm SHA256 .\BnG-Community-Pilot-0.2.85-P4-windows-x64.zip`. A matching digest identifies the file. Check the release source and provenance separately.
2. Extract the entire folder to a new local directory. Open **BnG-Community-Pilot-0.2.85-P4.exe** or the adjacent **Play BnG Community Pilot 0.2.85 P4** Windows shortcut. Keep them together. Node.js and a local portal are unnecessary.
3. Use the globe for English, German, Polish, Spanish or French. In **Settings**, confirm your game folder. In **Network**, choose a server, enter a nickname and select **Enter lobby**.

Windows needs the Microsoft Edge WebView2 Runtime. Playing requires DirectPlay, a supported Worms 2 Plus installation and compatible Worm2NAT. The client includes its own 32-bit DirectPlay helper. No external online wrapper is required. No game installation or Worm2NAT is bundled.

**Unsigned pilot.** Neither the Windows client nor its helper has an Authenticode signature. Windows may show an unknown publisher or a SmartScreen warning. Stop if the source or integrity is uncertain. Keep Windows protections enabled.

**Upgrading from P3?** Keep your verified P3 folder and back up your pilot profile before starting P4. Both use the same live profile. Follow the [update and recovery steps](docs/PLAYER-GUIDE.md#update-and-return-to-an-earlier-version) to protect pending reports.

See the [player guide](docs/PLAYER-GUIDE.md) for privacy, diagnostics, connection limits, updates and recovery. Read the [release notes](RELEASE-NOTES.md), [build instructions](docs/BUILDING.md), [test guide](docs/TESTING.md), [private security reporting guide](SECURITY.md) and [third-party notices](THIRD-PARTY-NOTICES.txt).

This is an unofficial community project. Original project code, documentation and graphics use the [MIT licence](LICENSE). Third-party components retain the terms in THIRD-PARTY-NOTICES.txt. Game names and marks belong to their respective owners. No game files or rights to redistribute the game are included.

Read the [privacy notice](docs/PRIVACY.md), [removal guide](docs/UNINSTALL.md), [Code signing policy](docs/CODE_SIGNING_POLICY.md) and [contribution guide](CONTRIBUTING.md).
