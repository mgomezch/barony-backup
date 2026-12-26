package backup

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type fileSig struct {
	size    int64
	modTime int64
}

// Watcher monitors all active Barony savegames directories using `fsnotify`
// combined with a debounce + stability + JSON validation gate and a lightweight
// periodic rescan fallback.  See Note [Non-atomic Barony save writes and cross-platform stability gate].
type Watcher struct {
	manager *Manager

	mu          sync.Mutex
	customDirs  []string
	watchedDirs map[string]bool
	seenSigs    map[string]fileSig
	pending     map[string]*time.Timer
	fsWatcher   *fsnotify.Watcher

	DebounceDelay       time.Duration
	StabilityDelay      time.Duration
	PollInterval        time.Duration
	MaxRetries          int
	DisableAutoDiscover bool
	OnDirsChanged       func(dirs []string)
}

// NewWatcher creates a cross-platform save Watcher backed by manager.
func NewWatcher(manager *Manager, customDirs []string) (*Watcher, error) {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &Watcher{
		manager:        manager,
		customDirs:     append([]string(nil), customDirs...),
		watchedDirs:    make(map[string]bool),
		seenSigs:       make(map[string]fileSig),
		pending:        make(map[string]*time.Timer),
		fsWatcher:      fsw,
		DebounceDelay:  250 * time.Millisecond,
		StabilityDelay: 150 * time.Millisecond,
		PollInterval:   4 * time.Second,
		MaxRetries:     10,
	}, nil
}

// SetCustomDirs updates the custom save directories and immediately refreshes watches.
func (w *Watcher) SetCustomDirs(dirs []string) {
	w.mu.Lock()
	w.customDirs = append([]string(nil), dirs...)
	w.mu.Unlock()
	w.RefreshWatches()
}

// WatchedDirs returns a sorted snapshot of currently watched directories.
func (w *Watcher) WatchedDirs() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]string, 0, len(w.watchedDirs))
	for d := range w.watchedDirs {
		out = append(out, d)
	}
	return out
}

func (w *Watcher) resolveDirs() []string {
	w.mu.Lock()
	custom := append([]string(nil), w.customDirs...)
	disableAuto := w.DisableAutoDiscover
	w.mu.Unlock()
	if disableAuto {
		var active []string
		for _, d := range custom {
			if info, err := os.Stat(d); err == nil && info.IsDir() {
				active = append(active, d)
			}
		}
		return active
	}
	return DiscoverSaveDirs(custom)
}

// PrimarySaveDir returns the first active save directory (preferring custom dirs).
func (w *Watcher) PrimarySaveDir() string {
	dirs := w.resolveDirs()
	if len(dirs) > 0 {
		return dirs[0]
	}
	return ""
}

// RefreshWatches adds fsnotify watches on any newly discovered Barony savegames directories.
func (w *Watcher) RefreshWatches() {
	dirs := w.resolveDirs()
	changed := false
	for _, d := range dirs {
		w.mu.Lock()
		already := w.watchedDirs[d]
		w.mu.Unlock()
		if already {
			continue
		}
		if err := w.fsWatcher.Add(d); err != nil {
			log.Printf("[barony-backup] Could not watch %s: %v", d, err)
			continue
		}
		w.mu.Lock()
		w.watchedDirs[d] = true
		w.mu.Unlock()
		changed = true
		log.Printf("[barony-backup] Watching %s", d)
		_, _ = w.manager.ScanDirectory(d, false)
		w.recordDirSigs(d)
	}

	if changed && w.OnDirsChanged != nil {
		w.OnDirsChanged(w.WatchedDirs())
	}
}

func (w *Watcher) recordDirSigs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !IsBaronySaveFilename(name) && !IsCompanionFilename(name) {
			continue
		}
		full := filepath.Join(dir, name)
		if info, err := e.Info(); err == nil {
			w.seenSigs[full] = fileSig{size: info.Size(), modTime: info.ModTime().UnixNano()}
		}
	}
}

// SnapshotNow forces an immediate backup of all saves across all active directories.
func (w *Watcher) SnapshotNow() ([]Snapshot, error) {
	w.RefreshWatches()
	dirs := w.resolveDirs()
	var all []Snapshot
	for _, d := range dirs {
		snaps, err := w.manager.ScanDirectory(d, true)
		if err != nil {
			return all, err
		}
		all = append(all, snaps...)
		w.recordDirSigs(d)
	}
	return all, nil
}

// Run starts watching until ctx is cancelled.
func (w *Watcher) Run(ctx context.Context) error {
	defer w.close()
	w.RefreshWatches()

	ticker := time.NewTicker(w.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.fsWatcher.Events:
			if !ok {
				return nil
			}
			// Ignore Remove and Rename so party-wipe deletion never affects backups.  See wrinkle (W3).
			if ev.Op&(fsnotify.Write|fsnotify.Create) == 0 {
				continue
			}
			name := filepath.Base(ev.Name)
			if IsBaronySaveFilename(name) || IsCompanionFilename(name) {
				w.scheduleFileBackup(ctx, ev.Name)
			}
		case err, ok := <-w.fsWatcher.Errors:
			if !ok {
				return nil
			}
			log.Printf("[barony-backup] Watcher error: %v", err)
		case <-ticker.C:
			w.RefreshWatches()
			w.pollWatchedDirs(ctx)
		}
	}
}

func (w *Watcher) pollWatchedDirs(ctx context.Context) {
	dirs := w.WatchedDirs()
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !IsBaronySaveFilename(name) && !IsCompanionFilename(name) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			full := filepath.Join(d, name)
			sig := fileSig{size: info.Size(), modTime: info.ModTime().UnixNano()}
			w.mu.Lock()
			prev, ok := w.seenSigs[full]
			if !ok || prev != sig {
				w.seenSigs[full] = sig
				w.mu.Unlock()
				w.scheduleFileBackup(ctx, full)
			} else {
				w.mu.Unlock()
			}
		}
	}
}

func (w *Watcher) scheduleFileBackup(ctx context.Context, path string) {
	w.mu.Lock()
	if t, exists := w.pending[path]; exists {
		t.Reset(w.DebounceDelay)
		w.mu.Unlock()
		return
	}
	w.pending[path] = time.AfterFunc(w.DebounceDelay, func() {
		w.mu.Lock()
		delete(w.pending, path)
		w.mu.Unlock()
		w.waitForStableAndBackup(ctx, path)
	})
	w.mu.Unlock()
}

// waitForStableAndBackup implements the stability and JSON validation gate.  See wrinkles (W1) and (W2).
func (w *Watcher) waitForStableAndBackup(ctx context.Context, path string) {
	name := filepath.Base(path)
	for attempt := 0; attempt < w.MaxRetries; attempt++ {
		if ctx.Err() != nil {
			return
		}
		info1, err := os.Stat(path)
		if err != nil {
			// File was deleted (e.g. party wipe) — nothing to back up.
			return
		}
		if info1.Size() == 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(w.StabilityDelay):
			}
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(w.StabilityDelay):
		}

		info2, err := os.Stat(path)
		if err != nil {
			return
		}
		if info1.Size() != info2.Size() || !info1.ModTime().Equal(info2.ModTime()) {
			continue
		}

		w.mu.Lock()
		w.seenSigs[path] = fileSig{size: info2.Size(), modTime: info2.ModTime().UnixNano()}
		w.mu.Unlock()

		if IsBaronySaveFilename(name) {
			_, err := w.manager.BackupSaveFile(path, false)
			if err == nil {
				return
			}
			if attempt+1 == w.MaxRetries {
				log.Printf("[barony-backup] Skipping invalid or incomplete save %s after %d tries: %v", path, w.MaxRetries, err)
			}
		} else if IsCompanionFilename(name) {
			_, err := w.manager.BackupCompanionFile(path)
			if err == nil {
				return
			}
		}
	}
}

func (w *Watcher) close() {
	w.mu.Lock()
	for _, t := range w.pending {
		t.Stop()
	}
	w.pending = make(map[string]*time.Timer)
	w.mu.Unlock()
	_ = w.fsWatcher.Close()
}
