package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/mgomezch/barony-backup/internal/backup"
	"github.com/mgomezch/barony-backup/internal/platform"
	"github.com/mgomezch/barony-backup/internal/tray"
)

// Version is set at release build time via -ldflags.
var Version = "dev"

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func main() {
	cfg := backup.LoadConfig()
	defaultBackupDir := cfg.BackupRoot
	if defaultBackupDir == "" {
		defaultBackupDir = backup.DefaultBackupRoot()
	}

	var backupDir string
	var saveDirs stringSliceFlag

	fs := flag.NewFlagSet("barony-backup", flag.ExitOnError)
	fs.StringVar(&backupDir, "backup-dir", defaultBackupDir, "Root directory for Barony save backups")
	fs.Var(&saveDirs, "save-dir", "Barony savegames directory to watch (may be repeated)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, `Barony Backup (%s) — automatic Barony save backup tray app & CLI

Usage:
  barony-backup [flags] [command]

Commands:
  tray       Run the menu bar / system tray app (default when run with no arguments)
  daemon     Run headless background watcher in the terminal
  snapshot   Immediately back up all current Barony saves
  list       List backed-up floor snapshots
  restore    Restore a backed-up save (usage: restore [latest|0|snapshot-name])
  version    Print version information

Flags:
`, Version)
		fs.PrintDefaults()
	}

	_ = fs.Parse(os.Args[1:])
	args := fs.Args()

	cmd := "tray"
	if len(args) > 0 {
		cmd = strings.ToLower(args[0])
		args = args[1:]
	}

	if cmd == "version" || cmd == "--version" || cmd == "-v" {
		fmt.Printf("barony-backup %s\n", Version)
		return
	}

	effectiveCustomDirs := append([]string(nil), saveDirs...)
	effectiveCustomDirs = append(effectiveCustomDirs, cfg.CustomSaveDirs...)

	manager, err := backup.NewManager(backupDir)
	if err != nil {
		log.Fatalf("Failed to initialize backup directory %s: %v", backupDir, err)
	}

	switch cmd {
	case "tray":
		setupLogFile(manager.BackupRoot)
		lock, err := platform.AcquireInstanceLock(manager.BackupRoot)
		if err != nil {
			log.Printf("[barony-backup] %v", err)
			platform.InfoDialog("Barony Backup", "Barony Backup is already running in your menu bar / system tray.")
			return
		}
		defer lock.Close()

		watcher, err := backup.NewWatcher(manager, effectiveCustomDirs)
		if err != nil {
			log.Fatalf("Failed to create filesystem watcher: %v", err)
		}
		tray.Run(manager, watcher, cfg, Version)

	case "daemon":
		watcher, err := backup.NewWatcher(manager, effectiveCustomDirs)
		if err != nil {
			log.Fatalf("Failed to create filesystem watcher: %v", err)
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		log.Printf("[barony-backup] Running headless daemon (backups -> %s)", manager.BackupRoot)
		if err := watcher.Run(ctx); err != nil {
			log.Fatalf("Watcher error: %v", err)
		}

	case "snapshot":
		dirs := backup.DiscoverSaveDirs(effectiveCustomDirs)
		if len(dirs) == 0 {
			fmt.Fprintln(os.Stderr, "No Barony savegames directories found.")
			os.Exit(1)
		}
		total := 0
		for _, d := range dirs {
			snaps, err := manager.ScanDirectory(d, true)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error scanning %s: %v\n", d, err)
				continue
			}
			total += len(snaps)
		}
		fmt.Printf("Created %d snapshot(s) in %s\n", total, manager.BackupRoot)

	case "list":
		snaps, err := manager.ListSnapshots()
		if err != nil {
			log.Fatalf("Failed to list snapshots: %v", err)
		}
		if len(snaps) == 0 {
			fmt.Printf("No snapshots found in %s\n", manager.HistoryDir)
			return
		}
		fmt.Printf("Backups in %s (most recent first):\n", manager.BackupRoot)
		limit := 25
		if len(snaps) < limit {
			limit = len(snaps)
		}
		for i := 0; i < limit; i++ {
			fmt.Printf("  [%2d] %s  (%s)\n", i, snaps[i].Name, snaps[i].DisplayLabel())
		}

	case "restore":
		target := "latest"
		if len(args) > 0 {
			target = args[0]
		}
		dirs := backup.DiscoverSaveDirs(effectiveCustomDirs)
		if len(dirs) == 0 {
			fmt.Fprintln(os.Stderr, "No Barony savegames directory found to restore into (pass --save-dir).")
			os.Exit(1)
		}
		restored, snap, err := manager.RestoreSnapshot(target, dirs[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "Restore failed: %v\n", err)
			os.Exit(1)
		}
		for _, p := range restored {
			fmt.Printf("Restored %s\n", p)
		}
		if snap != nil {
			fmt.Printf("Snapshot: %s\n", snap.DisplayLabel())
		}

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		fs.Usage()
		os.Exit(2)
	}
}

func setupLogFile(backupRoot string) {
	logPath := filepath.Join(backupRoot, "barony-backup.log")
	if info, err := os.Stat(logPath); err == nil && info.Size() > 1024*1024 {
		_ = os.Truncate(logPath, 0)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
}
