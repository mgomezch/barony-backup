package tray

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"fyne.io/systray"
	"github.com/mgomezch/barony-backup/internal/assets"
	"github.com/mgomezch/barony-backup/internal/backup"
	"github.com/mgomezch/barony-backup/internal/platform"
)

const maxSnapshotMenuItems = 15

// App wires together the background save Watcher and the native menu bar / system tray UI.
type App struct {
	manager *backup.Manager
	watcher *backup.Watcher
	cfg     backup.Config
	version string

	mu            sync.Mutex
	snapshots     []backup.Snapshot
	statusItem    *systray.MenuItem
	latestItem    *systray.MenuItem
	restoreLatest *systray.MenuItem
	emptySnapItem *systray.MenuItem
	snapSlots     []*systray.MenuItem
}

// Run starts the native menu bar / system tray application and blocks until Quit.
func Run(manager *backup.Manager, watcher *backup.Watcher, cfg backup.Config, version string) {
	app := &App{
		manager: manager,
		watcher: watcher,
		cfg:     cfg,
		version: version,
	}

	ctx, cancel := context.WithCancel(context.Background())

	onReady := func() {
		if runtime.GOOS == "windows" {
			systray.SetIcon(assets.TrayIconICO)
		} else {
			systray.SetTemplateIcon(assets.TrayIconTemplatePNG, assets.TrayIconColorPNG)
		}
		systray.SetTooltip("Barony Backup — automatic save backups")

		app.statusItem = systray.AddMenuItem("Starting watcher...", "Current watch status")
		app.statusItem.Disable()

		app.latestItem = systray.AddMenuItem("Latest: none yet", "Most recent backed-up save")
		app.latestItem.Disable()

		systray.AddSeparator()

		mBackupNow := systray.AddMenuItem("Backup Now", "Immediately back up current Barony saves")
		app.restoreLatest = systray.AddMenuItem("Restore Latest Save...", "Restore the most recent backed-up save into Barony")
		mRestoreMenu := systray.AddMenuItem("Restore Floor Snapshot", "Restore a specific floor snapshot")

		app.emptySnapItem = mRestoreMenu.AddSubMenuItem("No snapshots yet", "")
		app.emptySnapItem.Disable()

		app.snapSlots = make([]*systray.MenuItem, maxSnapshotMenuItems)
		for i := 0; i < maxSnapshotMenuItems; i++ {
			slotItem := mRestoreMenu.AddSubMenuItem("", "")
			slotItem.Hide()
			app.snapSlots[i] = slotItem

			idx := i
			go func() {
				for range slotItem.ClickedCh {
					app.handleRestoreIndex(idx)
				}
			}()
		}

		systray.AddSeparator()

		mOpenBackups := systray.AddMenuItem("Open Backups Folder", "Open your Barony backups folder")
		mOpenSaves := systray.AddMenuItem("Open Barony Savegames Folder", "Open Barony's savegames folder")
		mChooseFolder := systray.AddMenuItem("Choose Barony Savegames Folder...", "Manually select Barony's savegames folder")

		systray.AddSeparator()

		mAutostart := systray.AddMenuItemCheckbox(
			"Start at Login",
			"Launch Barony Backup automatically when you log in",
			platform.IsAutostartEnabled(),
		)
		mQuit := systray.AddMenuItem("Quit", "Stop Barony Backup")

		app.manager.OnChange = func(event string, snap *backup.Snapshot) {
			app.refreshUI()
			if event == "save" && snap != nil {
				platform.Notify("Barony save backed up", snap.DisplayLabel())
			}
		}
		app.watcher.OnDirsChanged = func(_ []string) {
			app.refreshUI()
		}

		go func() {
			if err := app.watcher.Run(ctx); err != nil {
				log.Printf("[barony-backup] Watcher stopped with error: %v", err)
			}
		}()

		app.refreshUI()

		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-mBackupNow.ClickedCh:
					app.handleBackupNow()
				case <-app.restoreLatest.ClickedCh:
					app.handleRestoreLatest()
				case <-mOpenBackups.ClickedCh:
					if err := platform.OpenFolder(app.manager.BackupRoot); err != nil {
						platform.InfoDialog("Barony Backup", fmt.Sprintf("Could not open backups folder:\n%v", err))
					}
				case <-mOpenSaves.ClickedCh:
					dir := app.watcher.PrimarySaveDir()
					if dir == "" {
						platform.InfoDialog(
							"Barony Backup",
							"No Barony savegames folder was found yet.\n\nUse \"Choose Barony Savegames Folder...\" to point Barony Backup to your Barony savegames directory.",
						)
					} else if err := platform.OpenFolder(dir); err != nil {
						platform.InfoDialog("Barony Backup", fmt.Sprintf("Could not open savegames folder:\n%v", err))
					}
				case <-mChooseFolder.ClickedCh:
					app.handleChooseSaveFolder()
				case <-mAutostart.ClickedCh:
					want := !mAutostart.Checked()
					if err := platform.SetAutostartEnabled(want); err != nil {
						platform.InfoDialog("Barony Backup", fmt.Sprintf("Could not update login setting:\n%v", err))
					} else {
						if want {
							mAutostart.Check()
						} else {
							mAutostart.Uncheck()
						}
					}
				case <-mQuit.ClickedCh:
					cancel()
					systray.Quit()
					return
				}
			}
		}()
	}

	onExit := func() {
		cancel()
	}

	systray.Run(onReady, onExit)
}

func (a *App) refreshUI() {
	dirs := a.watcher.WatchedDirs()
	snaps, _ := a.manager.ListSnapshots()

	a.mu.Lock()
	a.snapshots = snaps

	if len(dirs) == 0 {
		a.statusItem.SetTitle("Waiting for Barony savegames folder...")
	} else if len(dirs) == 1 {
		a.statusItem.SetTitle("Watching: " + shortenPath(dirs[0]))
	} else {
		a.statusItem.SetTitle(fmt.Sprintf("Watching %d Barony save folders", len(dirs)))
	}

	if len(snaps) == 0 {
		a.latestItem.SetTitle("Latest: no backups yet")
		a.restoreLatest.Disable()
		a.emptySnapItem.Show()
		systray.SetTooltip("Barony Backup — waiting for first save")
	} else {
		latestLabel := snaps[0].DisplayLabel()
		a.latestItem.SetTitle("Latest: " + latestLabel)
		a.restoreLatest.Enable()
		a.emptySnapItem.Hide()
		systray.SetTooltip("Barony Backup — " + latestLabel)
	}

	for i, item := range a.snapSlots {
		if i < len(snaps) {
			item.SetTitle(snaps[i].DisplayLabel())
			item.Show()
		} else {
			item.Hide()
		}
	}
	a.mu.Unlock()
}

func (a *App) handleBackupNow() {
	snaps, err := a.watcher.SnapshotNow()
	a.refreshUI()
	if err != nil {
		platform.InfoDialog("Barony Backup", fmt.Sprintf("Backup failed:\n%v", err))
		return
	}
	if len(snaps) == 0 {
		dir := a.watcher.PrimarySaveDir()
		if dir == "" {
			platform.InfoDialog(
				"Barony Backup",
				"No Barony savegames folder found.\n\nUse \"Choose Barony Savegames Folder...\" to select it.",
			)
		} else {
			platform.InfoDialog("Barony Backup", fmt.Sprintf("No .baronysave files currently found in:\n%s", dir))
		}
		return
	}
	platform.InfoDialog(
		"Barony Backup",
		fmt.Sprintf("Backed up %d save(s):\n%s", len(snaps), snaps[0].DisplayLabel()),
	)
}

func (a *App) handleRestoreLatest() {
	a.mu.Lock()
	if len(a.snapshots) == 0 {
		a.mu.Unlock()
		platform.InfoDialog("Barony Backup", "There are no saved snapshots to restore yet.")
		return
	}
	snap := a.snapshots[0]
	a.mu.Unlock()

	a.confirmAndRestore("latest", snap)
}

func (a *App) handleRestoreIndex(idx int) {
	a.mu.Lock()
	if idx < 0 || idx >= len(a.snapshots) {
		a.mu.Unlock()
		return
	}
	snap := a.snapshots[idx]
	a.mu.Unlock()

	a.confirmAndRestore(snap.Name, snap)
}

func (a *App) confirmAndRestore(target string, snap backup.Snapshot) {
	saveDir := a.watcher.PrimarySaveDir()
	if saveDir == "" {
		saveDir = snap.Meta.SourceDir
	}
	if saveDir == "" {
		platform.InfoDialog(
			"Barony Backup",
			"No Barony savegames folder found.\n\nUse \"Choose Barony Savegames Folder...\" first.",
		)
		return
	}

	msg := fmt.Sprintf(
		"Restore this Barony save?\n\n%s\n\nDestination:\n%s\n\n(Any existing save there will be copied to pre-restore/ first.)",
		snap.DisplayLabel(),
		saveDir,
	)
	if !platform.ConfirmDialog("Restore Barony Save", msg, "Restore") {
		return
	}

	restored, _, err := a.manager.RestoreSnapshot(target, saveDir)
	if err != nil {
		platform.InfoDialog("Restore Failed", fmt.Sprintf("Could not restore save:\n%v", err))
		return
	}
	platform.InfoDialog(
		"Barony Save Restored",
		fmt.Sprintf("Restored %d save file(s) from:\n%s\n\nYou can now load the game in Barony.", len(restored), snap.DisplayLabel()),
	)
}

func (a *App) handleChooseSaveFolder() {
	chosen, err := platform.PickFolder("Select Barony's savegames folder (or your Barony install folder)")
	if err != nil || strings.TrimSpace(chosen) == "" {
		return
	}
	chosen = filepath.Clean(chosen)

	// If the user picked the Barony installation or `.barony` root folder instead of
	// `savegames/` itself, automatically drill into `savegames/` when it exists.
	sub := filepath.Join(chosen, "savegames")
	if info, err := os.Stat(sub); err == nil && info.IsDir() {
		chosen = sub
	}

	a.mu.Lock()
	newCustom := []string{chosen}
	for _, existing := range a.cfg.CustomSaveDirs {
		if !strings.EqualFold(filepath.Clean(existing), chosen) {
			newCustom = append(newCustom, existing)
		}
	}
	a.cfg.CustomSaveDirs = newCustom
	cfgCopy := a.cfg
	a.mu.Unlock()

	if err := backup.SaveConfig(cfgCopy); err != nil {
		log.Printf("[barony-backup] Warning: could not save config: %v", err)
	}
	a.watcher.SetCustomDirs(cfgCopy.CustomSaveDirs)
	a.refreshUI()
	platform.InfoDialog("Barony Backup", fmt.Sprintf("Now watching Barony saves in:\n%s", chosen))
}

func shortenPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, home) {
		p = "~" + strings.TrimPrefix(p, home)
	}
	const maxLen = 46
	if len(p) <= maxLen {
		return p
	}
	return "..." + p[len(p)-(maxLen-3):]
}
