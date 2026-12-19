# BnG Community · Pilot 0.2.85 · P4

Extract the entire Windows x64 ZIP and open the EXE or its adjacent Play shortcut. With automatic portal access enabled, the client checks https://worms2.jajobeja.cloud at startup and may restore a saved session. Check the address and retry after an outage. No account is created automatically. The client waits for you to join a game lobby.

## Language

Use the globe to choose Deutsch, English, Polski, Español or Français. The choice is stored in this profile. Save work before changing language. Finish a game or leave the lobby first. Names, chat and the label Community remain unchanged.

## Set up your game

You can set up the game while it is closed. Lobby chat works without a game folder. A separate online wrapper is unnecessary for the integrated menu. Community keeps the external launcher disabled.

1. Open **Settings**. The client checks the saved location, identifiable running games, Windows installation records including GOG, and common game directories on fixed local drives. **Search again** refreshes the list. No full disk scan runs.
2. If the field is empty and exactly one installation is compatible, the client suggests it. When several qualify, select the one you want. If a saved path is missing, select its replacement yourself.
3. For a custom installation, use **Browse…** or type an absolute path. Select the folder containing both `worms2.exe` and `DATA`. Cancelling the dialog keeps your draft.
4. Check the status and choose **Save configuration** to remember the folder for this profile. Close any running copy of Worms 2 before starting a round.

**Ready for network play** means that the local game files match a supported build and the Worm2NAT checks passed. It says nothing about server availability. A game folder with `DATA/GAME.DAT` may still be usable for the library when the game version or network patch is incompatible. Check your Worms 2 Plus installation if the client flags the game version or provider.

Use a trusted local installation. Avoid network paths, linked directories and temporary round copies. Do not add untrusted DLLs or game modifications.

## Join a public lobby

1. Check the portal address and select your game folder.
2. Open **Network** and check that **Public lobby** is visible. Enter your player name and choose **Frag-Net** or **333networks**. Comparing servers reads the portal's room summary. Selecting a server alone leaves you disconnected.
3. Choose **Enter lobby** to connect over TCP to the selected server. Pick a room or enter a saved room. Other people may see your name, room messages and game offers. Keep access codes and personal information out of chat. Use **Leave server** when you finish.
4. To play, select your own compatible Worms 2 Plus installation under **Settings**. The client checks the game and Worm2NAT provider before preparing a round. The separate classic launcher is disabled. For league actions, use your own portal account.

## Connection limits

Each running client tracks the two servers separately. A change of nickname, signing out or switching back to a previous server keeps its limits. Closing the client clears these counters.

| Action | Limit |
| --- | --- |
| Connection attempts, manual and automatic combined | 6 per rolling minute and 16 per rolling hour |
| Room chat and private messages together | 6 attempts in 10 seconds |
| Game offers | 3 in 30 seconds |
| Room actions and game lookups | Separate limits of 6 each in 15 seconds |
| Manual refreshes | 2 in 5 seconds |

The first login is manual. After a loss, the client usually retries up to twice. Recovery after an overdue refresh, such as waking from sleep, allows up to five retries within the same limits. Waits grow from 10 to 20, 40, 80, 160 and then 300 seconds, plus a random delay of less than 20%. Three minutes of successful list updates on the same connection reset the delay. One brief login cannot reset it.

**Cancel** stops automatic retry. When a manual pause ends, choose **Enter lobby** to try again. Messages and offers are never resent automatically. Blocked attempts do not extend the wait. The countdown uses the local clock. Its diagnostic record contains only the server identifier, error category, failure count and retry deadline, and stays in memory.

## Find a ranking or sign in

Open **Community** and choose **Standings**. Choose **BnG** or **Roper**. **Refresh** requests the latest table. Room chat has no effect on either ranking.

For your own account, open **Account**, enter your access code and select **Sign in**. Never paste this code into chat. When available, **League details** opens the table and **My league** shows your own standing. Select **Sign out** to end your session.

Signing out removes the local session. Keep your access code private. A restored login reads your account without resubmitting pending reports. To resume eligible reports for your own verified matches, sign out and sign back in.

## Find an opponent

**For a casual game**, choose your player name, preferred rules and meeting place in the free play panel. **I’m ready** makes those details public for up to 15 minutes. You can renew the listing or choose **I’m no longer available**. Only the names of selected rules are shared. Posting your availability leaves you free to choose when to join a lobby.

**For a portal match**, sign in and open **Matches → My request**. In a lobby, **Find an opponent** opens the request for that room. Check the server, room, mode and length. Select **Post or renew request** to publish. The person who accepts hosts the game. You play as guest and check the result.

To withdraw a request, choose **Stop search**. Closing the panel leaves an active request in place. If another device changed the request, refresh before editing again. Use one device at a time with older portals that cannot check for simultaneous changes.

## Play an unrated friendly

1. In **Matches**, check the opponent, mode, server and room. Choose **Single game** or **Best of 3**. In a best-of-three, the first player to win twice takes the series.
2. Select **Unrated friendly** and check that the button reads **Invite to an unrated match**. Only the next guest should press it. The other player hosts. If the portal cannot confirm support, the client stops. A regular invitation may affect the standings.
3. If the response is missing, use **Check invitation**. Compare the game name and match details before trying again. Under **Details & reports**, choose **Check series score** to see the format and current round.
4. To finish a series, open its next round. To play a separate friendly after a confirmed result, choose **New friendly**. This opens a draft with the same opponent, mode, server and room. The unrated option stays selected. Choose the length, then send or select **Close draft**. To swap roles, have the previous host send the new invitation.

## Play a league match

Sign in and use your portal name in the lobby. The portal determines which actions are available for your account, game mode and round. Check the opponent, game name, server and room before accepting an invitation.

1. Open **Matches** to find your invitation. In a supported room you can also select a player to see your shared matches. **Find an opponent** lets you post a request when available. Check the mode and format before posting or accepting.
2. If you are the PC host, choose **Take over hosting** and verify the confirmation. Use **Open in Network** if the client offers it. Check that your game is selected, then choose **Host game** and your team.
3. As the guest, wait for the host to pair with the round. Choose **Open in Network** and enter the specified room if necessary. Once the matching offer appears, choose **Select offer**, check the host, then choose **Join** and your team.

### Pair an Android host

For an eligible reserved BnG round, the Windows guest can choose **Show Android match code**. After a restart, use **Open series** to find the current round and check its pairing status. Give the code privately to the intended host for this round only. The host enters it in the Android app with their own sign-in code. Keep both codes out of chat, screenshots and support reports. Once the portal reports **Android paired**, check the game name again before opening the round. Each new round needs its own code. If pairing remains pending, check the account and reservation before retrying.

### Confirm the result

Check the winner and duration before you confirm. The Roper host uses **Report result** to submit the winner and time manually. Outside tournaments, the Roper guest can confirm directly in the network result when the winner agrees and the two durations differ by at most five seconds. The host's reported duration counts. If the difference is larger, review the match in **Matches**.

For BnG, use **Compare durations** if offered. Confirm only if you agree with the reported result. If the winner or time is wrong, use **Dispute** where available or ask the organiser to check the round.

If a report changes while you are deciding, choose **Refresh** and read both reports again. Small differences between clocks are common. A missing receipt prompts the client to reload your matches once without resending your decision. If the portal is offline, wait until it returns. Check the game name and state before acting again. **Round confirmed** means the result has already been accepted.

### Continue a series or request a rematch

After **Round confirmed**, choose **Series & rematch**. Check the score and the new game name before opening the next round. After restarting the client, **Open series** lists active series for the selected mode. At 1–1 in a best-of-three, continue the existing series to play its deciding game.

For a completed eligible series, check **Rematch format** and choose **League rematch as guest** to invite the other player to host. A rematch starts a new series. For a tournament, use **View tournament** when available and follow the assigned pairing and tournament rules.

For an independent match after a regular game, agree on the host first. The next guest chooses **New invitation as guest**. This can send an invitation immediately. If the client finds several possible matches, compare the game names and hosts. Selecting a card opens its details. For a guaranteed unrated request, follow [Play an unrated friendly](#play-an-unrated-friendly).

## Visit and edit league profiles

Open **Matches → Details & reports** and choose either player's name. Use **Back to match** to reload the current reports. If you have an unsaved result, cancel the prompt to keep editing it.

To change your own profile, open **Community → Standings → BnG → League details**, select your name and choose **Edit profile**. Under **Public sections**, choose which parts visitors can see and arrange them in order. **Preview** stays on your PC. Check the public information for both BnG and Roper before choosing **Save profile**. Showing a hidden section can make its existing posts visible again.

Use the profile to manage your own match reports, gallery or guestbook entries where available. Check **Trophy cabinet** for honours. If a save is interrupted, reload the profile to see what the portal received before posting again.

## Help and diagnostics

Open Help and diagnostics, preview the contents, then choose a new ZIP name in a writable local folder outside the profile. Review the preview again after ten minutes or after saving. Nothing is uploaded. Share the file only with a trusted recipient. Deleting local diagnostics leaves any ZIP you saved in place.

The log under %LOCALAPPDATA%\BnG-Pilot\Community-Pilot\Live\diagnostics contains at most 2,048 events, 512 KiB and seven days of history. Cleanup runs at startup and during use. A temporary replacement can use a further 512 KiB. The ZIP includes events.jsonl, manifest.json with build information and the application digest, and SHA256SUMS.txt. Times, status categories and transitions can reveal when you played. Names, chat, network addresses, personal paths, game files, session contents and raw messages are excluded.

## Update and return to an earlier version

1. Close the game and client. Keep the verified P3 folder and make a private backup of `%LOCALAPPDATA%\BnG-Pilot\Community-Pilot\Live`, including pending reports.
2. Verify the P4 ZIP and extract it to a fresh folder. Both builds use the same live profile. Check your settings and pending matches after starting P4.
3. To return to [0.2.47 P3](https://github.com/janoschumacher-arch/bng-community-pilot/releases/tag/v0.2.47-community.pilot.3), close the client and game. Save the entire P4 profile separately before restoring your matching P3 backup. Open the verified P3 folder. Check the portal before resubmitting anything. Keep P4 and its profile for outstanding friendlies or newer reports.

Preview 0.2.45 profiles under %LOCALAPPDATA%\BnG-Pilot\Community-0.2.45 stay in place. Resolve pending reports with their original profile and portal before retiring a preview. Sign in anew and select your folder in the pilot. Never move credentials, session or report files between portals. If an old report needs recovery, contact the maintainer privately before retrying.

Privacy details are in [PRIVACY.md](PRIVACY.md), and [UNINSTALL.md](UNINSTALL.md) explains removal. You can disable automatic portal access at startup under Help and diagnostics in Settings. The choice is stored in the current profile.
