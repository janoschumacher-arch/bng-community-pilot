# BnG Community · Pilot 0.2.85 · P4

Windows x64 · 19 December 2026 · v0.2.85-community.pilot.4

* **Unrated friendlies.** Invite a player to a single game or a best-of-three. After a confirmed friendly, **New friendly** fills in a draft. Both players can review the previous result. Only the next guest sends the invitation.
* **Finding a game.** Share your availability for up to 15 minutes. For a portal match, post, renew or withdraw your own request from the room. A compatible portal checks for changes made on another device before saving.
* **Invitations and series.** Check for an existing invitation after an interrupted reply. Choose whether to continue a series, request a linked league rematch or invite the same player to a separate match.
* **Guest decisions.** Review the latest host and guest reports. If the reports change during confirmation, refresh the match and check again. A missing receipt triggers a read of the match list without repeating the decision.
* **Profiles.** Open a profile from either name on a match. Preview your public sections, manage posts and check the trophy cabinet. Return to the match to see the latest reports.
* **Android pairing.** Resume an eligible BnG round from **Open series** and check whether the host has paired. Use the match code for the current round only.

These features require the corresponding portal support and permissions. An unavailable friendly request never becomes a regular invitation automatically. The client and its native helper are unsigned. Check the release-specific review for test coverage. Local checks cannot establish public server availability.

Keep the verified [P3 release](https://github.com/janoschumacher-arch/bng-community-pilot/releases/tag/v0.2.47-community.pilot.3) and its profile backup. See the [player guide](docs/PLAYER-GUIDE.md#update-and-return-to-an-earlier-version) before going back.

## BnG Community · Pilot 0.2.47 · P3

Windows x64 · 18 December 2026 · v0.2.47-community.pilot.3

* Find shared matches from the player list, check league invitations and select a matching offer. Hosting and joining each require an explicit action.
* Check the score from **Series & rematch** and open the next eligible round from the confirmed result. Use **Open series** to resume after a restart.
* Ask your opponent to host a league rematch and choose a single game or best-of-three where available.
* For eligible BnG rounds, a Windows guest can show the Android match code and check the pairing status before joining.
* In regular Roper games, the host reports the result manually. The guest can confirm directly when the winner agrees and the clocks differ by up to five seconds. Larger differences require a review in **Matches**.
* Use tournament links to check assigned pairings when the portal offers them.

These features depend on the portal API, account permissions and round state. The Windows pilot is unsigned. A local test does not establish public server availability or compatibility with every installation. Check the [player guide](docs/PLAYER-GUIDE.md) for requirements, profile backup and recovery. Keep the previous verified package until you have checked your settings and pending reports.

## BnG Community · Pilot 0.2.46 · P2

Windows x64 · 17 December 2026 · v0.2.46-community.pilot.2

* Public source and original project artwork are available under MIT. The privacy and removal guides explain local storage and network access.
* The native helper includes the same product and version metadata as the client. Automatic portal access at startup can be disabled in Settings.
* The desktop now opens the community portal directly. Check the address and connection status on screen and retry after an outage. The client only joins a public lobby when you ask.
* A stable pilot profile keeps your settings across updates. Preview profiles remain separate. Sign in again and select your installation on first use.
* One game folder is enough for the integrated network menu. The client checks the DirectPlay provider again before launching a round.
* Help and diagnostics shows the build and a preview of a local support ZIP. You decide whether to save or share it. Five interface languages are available.
* Updated Go dependencies and added checks for Windows filenames, damaged input, session isolation and diagnostic privacy.

### P2 limits and recovery

This pilot is unsigned. Public servers, independent-device play and every game modification have not been validated for this candidate. Server availability and account permissions determine which community features work. You need WebView2 and, for games, your own supported Worms 2 Plus, Worm2NAT and DirectPlay. A locally trusted installation is essential.

Update manually by downloading a verified ZIP, closing the game and client, backing up the profile and extracting to a fresh folder. Keep the previous package. To return, close the new version and use the previous verified folder with its matching profile. Preserve pending reports and never transfer session files to another portal. See the player guide for details.
