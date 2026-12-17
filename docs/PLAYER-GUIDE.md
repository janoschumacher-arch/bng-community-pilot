# BnG Community · Pilot 0.2.46 · P2

Extract the entire Windows x64 ZIP and open the EXE or its adjacent Play shortcut. At startup the client checks https://worms2.jajobeja.cloud and may restore a saved session. Check the address and retry after an outage. No account is created automatically. The client waits for you to join a game lobby.

## Language

Use the globe to choose Deutsch, English, Polski, Español or Français. The choice is stored in this profile. Save work before changing language. Finish a game or leave the lobby first. Names, chat and the label Community remain unchanged.

## Set up your game

You can set up the game while it is closed. Lobby chat works without a game folder. A separate online wrapper is unnecessary for the integrated menu. Community keeps the external launcher disabled.

1. Open **Settings**. The client checks the saved location, identifiable running games, Windows installation records including GOG, and common game directories on fixed local drives. **Search again** refreshes the list. No full disk scan runs.
2. If the field is empty and exactly one installation is compatible, the client suggests it. When several qualify, select the one you want. If a saved path is missing, select its replacement yourself.
3. For a custom installation, use **Browse…** or type an absolute path. Select the folder containing `worms2.exe` and `DATA`, rather than the `DATA` subfolder. Cancelling the dialog keeps your draft.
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

## Help and diagnostics

Open Help and diagnostics, preview the contents, then choose a new ZIP name in a writable local folder outside the profile. Review the preview again after ten minutes or after saving. Nothing is uploaded. Share the file only with a trusted recipient. Deleting local diagnostics leaves any ZIP you saved in place.

The log under %LOCALAPPDATA%\BnG-Pilot\Community-Pilot\Live\diagnostics contains at most 2,048 events, 512 KiB and seven days of history. Cleanup runs at startup and during use. A temporary replacement can use a further 512 KiB. The ZIP includes events.jsonl, manifest.json with build information and the application digest, and SHA256SUMS.txt. Times, status categories and transitions can reveal when you played. Names, chat, network addresses, personal paths, game files, session contents and raw messages are excluded.

## Update and return to an earlier version

Close the game and client. Back up %LOCALAPPDATA%\BnG-Pilot\Community-Pilot\Live privately, including pending reports. Download and verify the new ZIP and extract it separately. Pilot updates reuse the Live profile. To return, close the app, preserve the current profile separately and open the previous verified package with its matching backup. Keep newer pending reports separate to avoid data loss or duplicate submissions.

Preview 0.2.45 profiles under %LOCALAPPDATA%\BnG-Pilot\Community-0.2.45 stay in place. Resolve pending reports with their original profile and portal before retiring a preview. Sign in anew and select your folder in the pilot. Never move credentials, session or report files between portals. If an old report needs recovery, contact the maintainer privately before retrying.

Privacy details are in [PRIVACY.md](PRIVACY.md), and [UNINSTALL.md](UNINSTALL.md) explains removal. You can disable automatic portal access at startup under Help and diagnostics in Settings. The choice is stored in the current profile.
