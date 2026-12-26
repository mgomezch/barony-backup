Important note: except for this note at the very beginning of this document, which I wrote myself, I (@mgomezch) generated 100% of this repository with Gemini 4 Neon running in Antigravity.  I haven't tested this on Windows or Mac, only on Linux where I play myself.  Moreover, I haven't actually tested this full project with the game, though I did use an ad-hoc script (that was the basis for this project, and that I also generated in Antigravity) to back up and restore saves for the game and it worked great.  Another thing you may want to try, if you're trying to restore multiplayer saves, is getting your agents to reconstruct save files from `savegames/scores_multiplayer.json`.  I had great success doing this for multiplayer games where I had backups with that script for my own game as the server host, but the folks playing with me didn't have their saves backed up; the agent was able to reconstruct their save files almost perfectly, though with some minor loss of inventory data details.

# Barony Backup

Automatic save backup menu bar / system tray app (and CLI) for [Barony](https://www.baronygame.com/) on **macOS**, **Windows**, and **Linux**.

Barony deletes your `savegame0_mp.baronysave` file whenever the whole party dies.  Barony Backup watches your Barony `savegames/` directory in the background and saves a validated, timestamped copy of every floor—plus companion `scores_multiplayer.json` files—so you can restore any floor in two clicks.

## Download & install

Download the latest release from the [Releases](https://github.com/mgomezch/barony-backup/releases/latest) page.

### macOS (Apple Silicon & Intel)

**Fastest way (Terminal — avoids macOS quarantine prompts):**
```sh
curl -fsSL https://github.com/mgomezch/barony-backup/releases/latest/download/BaronyBackup-macOS-universal.zip -o /tmp/BaronyBackup.zip \
  && rm -rf /tmp/BaronyBackup \
  && unzip -oq /tmp/BaronyBackup.zip -d /tmp/BaronyBackup \
  && rm -rf "/Applications/Barony Backup.app" \
  && mv "/tmp/BaronyBackup/Barony Backup.app" /Applications/ \
  && open "/Applications/Barony Backup.app"
```

**Or via browser download:**
1. Download `BaronyBackup-macOS-universal.zip` and double-click to unzip.
2. Drag **Barony Backup.app** into **Applications**.
3. Open it from **Applications**.  If macOS blocks the unsigned app on first launch, open **System Settings → Privacy & Security → Open Anyway** (or run `xattr -cr "/Applications/Barony Backup.app"` in Terminal).
4. Click the shield icon in your top menu bar and check **Start at Login**.

### Windows (64-bit)

1. Download `BaronyBackup-Windows-x64.zip` and extract it to a permanent folder (e.g. `Documents\BaronyBackup`).
2. Double-click **BaronyBackup.exe**.  If Windows SmartScreen appears once, click **More info → Run anyway**.
3. Look for the blue-and-gold shield icon in your system tray (bottom-right near the clock; click `^` if hidden).
4. Right-click the shield icon and check **Start at Login**.

### Restoring a save after dying

1. Click (macOS) or right-click (Windows) the shield icon in your menu bar / system tray.
2. Choose **Restore Latest Save...** (or pick any earlier floor under **Restore Floor Snapshot**).
3. Confirm the dialog—any existing save in `savegames/` is copied to `~/barony-backups/pre-restore/` first—and load your game in Barony.

## How it safely handles Barony's non-atomic save writes

Barony does not write `.baronysave` files atomically via a temporary file and `rename(2)`; its `FileHelper::writeObjectInternal` opens the target save directly with `fopen(..., "wb")` (truncating it to 0 bytes), streams JSON through stdio, and calls `fclose()`.

To avoid copying half-written files across macOS (`kqueue`), Windows (`ReadDirectoryChangesW`), and Linux (`inotify`):
- Write events are debounced per file and gated on `(size, mtime)` stability.
- Every `.baronysave` is parsed as JSON and verified (`"magic_cookie": "BARONYJSONSAVE"` and non-empty `"players"`) before committing a backup.
- `Remove` and `Rename` events are ignored, so party-wipe deletion never affects your backups while death-time `scores_multiplayer.json` updates are archived alongside the latest snapshot.
- File modification times (`st_mtime`) are preserved on both backup and restore so Barony's save hash verification succeeds.

## Save folder discovery

Barony Backup automatically discovers standard Barony save locations:
- **macOS:** `~/.barony/savegames`, `~/.barony/epicgames/savegames`, and Steam libraries
- **Windows:** All Steam libraries parsed from `libraryfolders.vdf` (`steamapps\common\Barony\savegames`), Epic Games, and GOG
- **Linux:** Flatpak Steam (`~/.var/app/com.valvesoftware.Steam/.barony/savegames`), native `~/.barony/savegames`, and Steam libraries

If Barony is installed in an unusual location, click **Choose Barony Savegames Folder...** in the tray menu.

## CLI usage

The same binary also supports terminal commands:
```sh
barony-backup tray                  # Run menu bar / system tray app (default)
barony-backup daemon                # Run headless background watcher
barony-backup snapshot              # Force an immediate backup
barony-backup list                  # List backed-up floor snapshots
barony-backup restore [latest|0]    # Restore latest or numbered snapshot
```
