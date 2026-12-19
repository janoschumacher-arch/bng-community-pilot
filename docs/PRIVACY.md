# Privacy

BnG Community uses a local Windows profile and the selected network services.
The normal portal address is https://worms2.jajobeja.cloud. Joining a game
lobby is a separate action. This pilot has no advertising SDK or automatic
diagnostic upload.

At startup the client normally checks the portal's health. If a sign-in was
saved, it also restores the session and reads your account. In Settings,
Help and diagnostics, you can disable automatic portal access for subsequent
starts. The sign-in and retry buttons still contact the portal when chosen.
The setting is specific to this profile. A new profile uses the default.

The portal receives your network address and the requests needed for the
features you use. Signing in sends an access code over HTTPS and stores a
Windows-protected session token locally. Account and match actions send the
values you choose to the portal. Lobby servers receive your nickname, room
actions and messages when you enter them. Other players can see offers and
room chat. DirectPlay and Worm2NAT exchange connection and game data with the
selected relay and peers. The operators of those services control their
processing and retention. Keep private codes out of messages.

Choosing **I’m ready** publishes your player name, selected rule names and
meeting place for up to 15 minutes. The client keeps the key for updating
or withdrawing that listing in memory. If the portal cannot be reached,
the listing may remain visible until it expires. A separate opponent
request is public once you choose **Post or renew request**.

Your profile preview stays on this PC. Review the public sections for
both BnG and Roper before saving. Restoring a hidden section can make
earlier posts visible again. An unrated friendly still creates a match
record for the players. Treat the Android pairing code as private.

The local profile holds settings, WebView2 browser data, protected sign-in
data, library contents and pending match reports. A round uses a private
copy of selected files from your own game installation. The client reads
game results for the operations you start. It does not include your game
files in a diagnostic package.

Diagnostics are local, limited to seven days, 2,048 events and 512 KiB of
history, with up to another 512 KiB while replacing the file. You can preview
and save a support ZIP. It contains technical categories, times and state
changes, version data and checksums. It excludes access codes, tokens,
message text, names, network addresses and personal file paths. A preview
expires after ten minutes. Nothing is submitted automatically. Sharing a ZIP
is your own choice. Deleting the local history does not delete separately
saved exports.

WebView2 is supplied by Microsoft and has its own runtime, update mechanism
and [privacy information](https://privacy.microsoft.com/privacystatement).
Downloading from GitHub is subject to
[GitHub's privacy statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement).

Use the public issue tracker for a problem description with invented data.
For a vulnerability or sensitive diagnostic information use the repository's
private security reporting route. Do not attach profiles, credentials or
game files to a public issue. See SECURITY.md and the removal instructions
in UNINSTALL.md.
