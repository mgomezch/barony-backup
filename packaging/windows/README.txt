Barony Backup for Windows
=========================

Barony Backup runs quietly in your Windows system tray (blue & gold shield
icon near the clock) and automatically backs up every Barony save the moment
the game finishes writing it — so dying in Barony never wipes your run.

How to install
--------------
1. Extract this zip to a permanent folder (for example, Documents\BaronyBackup).
2. Double-click "BaronyBackup.exe".
   - Because the app is unsigned, Windows SmartScreen may appear once:
     click "More info" -> "Run anyway".
3. Find the shield icon in your system tray (bottom-right near the clock;
   click the "^" arrow if Windows hid it).
4. Right-click the shield icon and check "Start at Login" so it starts
   automatically whenever you turn on your PC.
   (If Barony is installed in a custom folder it didn't auto-detect,
    click "Choose Barony Savegames Folder..." in the tray menu.)

How to restore after a party wipe
---------------------------------
1. Right-click the shield icon in the system tray.
2. Click "Restore Latest Save..." (or pick an earlier floor under
   "Restore Floor Snapshot").
3. Click OK, then load your save in Barony!

Where backups are stored
------------------------
%USERPROFILE%\barony-backups\
  latest\       - Most recent valid save + scores_multiplayer.json
  history\      - Every floor snapshot, timestamped and deduplicated
  pre-restore\  - Safety copy taken before any restore overwrites a file
