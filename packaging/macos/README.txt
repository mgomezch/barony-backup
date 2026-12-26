Barony Backup for macOS
=======================

Barony Backup runs quietly in your Mac's top menu bar (shield icon) and
automatically backs up every Barony save the moment the game finishes
writing it — so dying in Barony never wipes your run.

How to install
--------------
1. Drag "Barony Backup.app" into your Applications folder.
2. Open "Barony Backup" from Applications.
   - Because the app is not Apple-notarized, macOS may block it the first time.
   - To allow it: open System Settings -> Privacy & Security, scroll down,
     and click "Open Anyway" next to "Barony Backup" (or run in Terminal:
     xattr -cr "/Applications/Barony Backup.app" && open "/Applications/Barony Backup.app").
3. Click the shield icon in your top menu bar and check "Start at Login"
   so it runs automatically whenever you log in.

How to restore after a party wipe
---------------------------------
1. Click the shield icon in the top menu bar.
2. Click "Restore Latest Save..." (or pick an earlier floor under
   "Restore Floor Snapshot").
3. Confirm the dialog, then load your save in Barony!

Where backups are stored
------------------------
~/barony-backups/
  latest/       - Most recent valid save + scores_multiplayer.json
  history/      - Every floor snapshot, timestamped and deduplicated
  pre-restore/  - Safety copy taken before any restore overwrites a file
