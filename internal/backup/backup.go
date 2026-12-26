package backup

/*-
Note [Non-atomic Barony save writes and cross-platform stability gate] (generated)
~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~~
Barony does not write `.baronysave` or `scores*.json` files atomically via a
temporary file and `rename(2)`.  Instead, `FileHelper::writeObjectInternal` in
Barony's `src/json.cpp` opens the target path directly with `fopen(filename, "wb")`,
truncating any existing file to 0 bytes, streams the serialized JSON via `fputs`,
and finally calls `fclose(fp)`.

On macOS (`kqueue`/`FSEvents`) and Windows (`ReadDirectoryChangesW`), filesystem
watchers emit write events as soon as the file is truncated or as stdio flushes
intermediate buffers—unlike Linux's `IN_CLOSE_WRITE`.  Copying immediately on a
write event would therefore capture an empty or half-written JSON file.

To guarantee every backup is complete and valid on all three operating systems:
  (W1) `Watcher` debounces `Write`/`Create` events per file and waits until both
       file size and modification time remain stable before attempting a backup.
  (W2) `ValidateBaronySave` parses the `.baronysave` file as JSON and verifies
       `"magic_cookie" == "BARONYJSONSAVE"` and a non-empty `"players"` array;
       companion `.json` files must pass `json.Valid`.  If parsing fails (e.g.
       Barony is still flushing buffers or holds a write handle on Windows), the
       watcher retries with short backoff.
  (W3) `Watcher` ignores `Remove` and `Rename` events, so when a party dies and
       Barony deletes `savegame0_mp.baronysave`, all backups remain untouched
       while the death-time write to `scores_multiplayer.json` is captured.
  (W4) Both backup and restore preserve `st_mtime` via `AtomicCopyPreserveMtime`
       because Barony's `getSaveGameInfo` (`src/scores.cpp`) seeds its save hash
       verification from the file's modification timestamp.
*/

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CompanionFiles are extra JSON files in Barony's savegames directory that are
// archived alongside saves (including death-time `scores_multiplayer.json`).
var CompanionFiles = []string{
	"scores_multiplayer.json",
	"scores.json",
	"compendium_items.json",
	"compendium_progress.json",
}

var sanitizeRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SaveHeader captures the subset of fields validated and indexed from a `.baronysave` file.
type SaveHeader struct {
	MagicCookie     string            `json:"magic_cookie"`
	GameName        string            `json:"game_name"`
	Timestamp       string            `json:"timestamp"`
	DungeonLvl      int               `json:"dungeon_lvl"`
	LevelTrack      int               `json:"level_track"`
	MultiplayerType int               `json:"multiplayer_type"`
	PlayerNum       int               `json:"player_num"`
	GameKey         uint64            `json:"gamekey"`
	LobbyKey        uint64            `json:"lobbykey"`
	MapSeed         uint64            `json:"mapseed"`
	Players         []json.RawMessage `json:"players"`
}

// SnapshotMeta is written to `backup_meta.json` inside each history snapshot folder.
type SnapshotMeta struct {
	SaveFile        string `json:"save_file"`
	SourceDir       string `json:"source_dir"`
	Timestamp       string `json:"timestamp"`
	BackedUpAt      string `json:"backed_up_at"`
	GameName        string `json:"game_name"`
	DungeonLvl      int    `json:"dungeon_lvl"`
	LevelTrack      int    `json:"level_track"`
	MultiplayerType int    `json:"multiplayer_type"`
	PlayerNum       int    `json:"player_num"`
	GameKey         uint64 `json:"gamekey"`
	LobbyKey        uint64 `json:"lobbykey"`
	MapSeed         uint64 `json:"mapseed"`
	SHA256          string `json:"sha256"`
}

// Snapshot represents one backed-up snapshot directory under `history/`.
type Snapshot struct {
	Name string
	Path string
	Meta SnapshotMeta
}

// DisplayLabel returns a compact human-readable label for menus and CLI listings.
func (s Snapshot) DisplayLabel() string {
	gname := strings.TrimSpace(s.Meta.GameName)
	if gname == "" {
		gname = "Barony"
	}
	mode := "SP"
	if s.Meta.MultiplayerType == 1 || s.Meta.MultiplayerType == 2 {
		mode = "MP"
	}
	ts := s.Meta.Timestamp
	if ts == "" {
		ts = s.Meta.BackedUpAt
	}
	return fmt.Sprintf("Floor %d · %s (%s) · %s", s.Meta.DungeonLvl, gname, mode, ts)
}

// IsBaronySaveFilename reports whether name is a Barony save file.
func IsBaronySaveFilename(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") {
		return false
	}
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".baronysave") || strings.HasSuffix(lower, ".baronysave_mp")
}

// IsCompanionFilename reports whether name is a tracked companion JSON file.
func IsCompanionFilename(name string) bool {
	lower := strings.ToLower(name)
	for _, c := range CompanionFiles {
		if lower == c {
			return true
		}
	}
	return false
}

// SanitizeLabel turns arbitrary character names or timestamps into safe folder segments.
func SanitizeLabel(text string) string {
	cleaned := sanitizeRe.ReplaceAllString(strings.TrimSpace(text), "_")
	cleaned = strings.Trim(cleaned, "_")
	if cleaned == "" {
		return "run"
	}
	return cleaned
}

// SHA256File computes the hex-encoded SHA-256 digest of path.
func SHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ValidateBaronySave parses and validates a `.baronysave` file.  See wrinkle (W2).
func ValidateBaronySave(path string) (*SaveHeader, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, errors.New("empty save file")
	}
	var hdr SaveHeader
	if err := json.Unmarshal(raw, &hdr); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if hdr.MagicCookie != "BARONYJSONSAVE" {
		return nil, fmt.Errorf("unexpected magic_cookie %q", hdr.MagicCookie)
	}
	if len(hdr.Players) == 0 {
		return nil, errors.New("save file has empty players array")
	}
	return &hdr, nil
}

// ValidateCompanionJSON checks that a companion JSON file is non-empty and valid JSON.
func ValidateCompanionJSON(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(raw) == 0 || !json.Valid(raw) {
		return errors.New("incomplete or invalid companion JSON")
	}
	return nil
}

// AtomicCopyPreserveMtime copies src to dst via a temporary file in dst's
// directory while preserving modification time.  See wrinkle (W4).
func AtomicCopyPreserveMtime(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmpFile, err := os.CreateTemp(filepath.Dir(dst), ".barony-backup-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, in); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	modTime := srcInfo.ModTime()
	if err := os.Chtimes(tmpPath, modTime, modTime); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Manager coordinates save validation, deduplicated backups, listing, and safe restores.
type Manager struct {
	mu              sync.Mutex
	BackupRoot      string
	LatestDir       string
	HistoryDir      string
	PreRestoreDir   string
	lastSHA256      map[string]string
	lastSnapshotDir string
	OnChange        func(event string, snap *Snapshot)
}

// NewManager creates a Manager rooted at backupRoot and seeds SHA-256 deduplication state.
func NewManager(backupRoot string) (*Manager, error) {
	if strings.TrimSpace(backupRoot) == "" {
		backupRoot = DefaultBackupRoot()
	}
	absRoot, err := filepath.Abs(backupRoot)
	if err != nil {
		absRoot = filepath.Clean(backupRoot)
	}
	m := &Manager{
		BackupRoot:    absRoot,
		LatestDir:     filepath.Join(absRoot, "latest"),
		HistoryDir:    filepath.Join(absRoot, "history"),
		PreRestoreDir: filepath.Join(absRoot, "pre-restore"),
		lastSHA256:    make(map[string]string),
	}
	if err := os.MkdirAll(m.LatestDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(m.HistoryDir, 0o755); err != nil {
		return nil, err
	}
	m.seedExistingHashes()
	return m, nil
}

func (m *Manager) seedExistingHashes() {
	entries, err := os.ReadDir(m.LatestDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			full := filepath.Join(m.LatestDir, e.Name())
			if digest, err := SHA256File(full); err == nil {
				m.lastSHA256[e.Name()] = digest
			}
		}
	}
	if snaps, err := m.ListSnapshots(); err == nil && len(snaps) > 0 {
		m.lastSnapshotDir = snaps[0].Path
	}
}

// BackupSaveFile validates and backs up savePath into `latest/` and `history/`.
// Returns (nil, nil) if the file is unchanged and force is false.
func (m *Manager) BackupSaveFile(savePath string, force bool) (*Snapshot, error) {
	info, err := os.Stat(savePath)
	if err != nil || info.IsDir() {
		return nil, err
	}

	hdr, err := ValidateBaronySave(savePath)
	if err != nil {
		return nil, err
	}

	digest, err := SHA256File(savePath)
	if err != nil {
		return nil, err
	}

	name := filepath.Base(savePath)
	saveDir := filepath.Dir(savePath)

	m.mu.Lock()
	if !force && m.lastSHA256[name] == digest {
		m.mu.Unlock()
		return nil, nil
	}
	m.lastSHA256[name] = digest
	m.mu.Unlock()

	latestTarget := filepath.Join(m.LatestDir, name)
	if err := AtomicCopyPreserveMtime(savePath, latestTarget); err != nil {
		return nil, fmt.Errorf("copy to latest: %w", err)
	}

	rawTS := strings.TrimSpace(hdr.Timestamp)
	if rawTS == "" {
		rawTS = time.Now().Format("2006-01-02 15-04-05")
	}
	tsSlug := SanitizeLabel(strings.ReplaceAll(rawTS, " ", "_"))
	stem := strings.TrimSuffix(name, ".baronysave")
	stem = strings.TrimSuffix(stem, ".baronysave_mp")
	gamename := SanitizeLabel(hdr.GameName)
	snapName := fmt.Sprintf("%s_%s_lvl%02d_%s_%d", tsSlug, stem, hdr.DungeonLvl, gamename, hdr.GameKey)
	snapDir := filepath.Join(m.HistoryDir, snapName)
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		return nil, err
	}

	snapTarget := filepath.Join(snapDir, name)
	if err := AtomicCopyPreserveMtime(savePath, snapTarget); err != nil {
		return nil, fmt.Errorf("copy to history: %w", err)
	}

	// Copy companion files if present and valid JSON.
	for _, comp := range CompanionFiles {
		compSrc := filepath.Join(saveDir, comp)
		if ValidateCompanionJSON(compSrc) != nil {
			continue
		}
		if err := AtomicCopyPreserveMtime(compSrc, filepath.Join(m.LatestDir, comp)); err == nil {
			_ = AtomicCopyPreserveMtime(compSrc, filepath.Join(snapDir, comp))
			if cd, err := SHA256File(compSrc); err == nil {
				m.mu.Lock()
				m.lastSHA256[comp] = cd
				m.mu.Unlock()
			}
		}
	}

	meta := SnapshotMeta{
		SaveFile:        name,
		SourceDir:       saveDir,
		Timestamp:       rawTS,
		BackedUpAt:      time.Now().Format("2006-01-02 15:04:05"),
		GameName:        hdr.GameName,
		DungeonLvl:      hdr.DungeonLvl,
		LevelTrack:      hdr.LevelTrack,
		MultiplayerType: hdr.MultiplayerType,
		PlayerNum:       hdr.PlayerNum,
		GameKey:         hdr.GameKey,
		LobbyKey:        hdr.LobbyKey,
		MapSeed:         hdr.MapSeed,
		SHA256:          digest,
	}
	metaRaw, err := json.MarshalIndent(meta, "", "  ")
	if err == nil {
		_ = os.WriteFile(filepath.Join(snapDir, "backup_meta.json"), metaRaw, 0o644)
	}

	snap := &Snapshot{
		Name: snapName,
		Path: snapDir,
		Meta: meta,
	}

	m.mu.Lock()
	m.lastSnapshotDir = snapDir
	cb := m.OnChange
	m.mu.Unlock()

	log.Printf("[barony-backup] Backed up %s (floor=%d, game_name=%q, gamekey=%d) -> %s",
		name, hdr.DungeonLvl, hdr.GameName, hdr.GameKey, snapDir)

	if cb != nil {
		cb("save", snap)
	}
	return snap, nil
}

// BackupCompanionFile archives an updated `scores*.json` or `compendium*.json`
// into `latest/` and the most recent snapshot directory.  See wrinkle (W3).
func (m *Manager) BackupCompanionFile(compPath string) (bool, error) {
	if err := ValidateCompanionJSON(compPath); err != nil {
		return false, err
	}
	digest, err := SHA256File(compPath)
	if err != nil {
		return false, err
	}
	name := filepath.Base(compPath)

	m.mu.Lock()
	if m.lastSHA256[name] == digest {
		m.mu.Unlock()
		return false, nil
	}
	m.lastSHA256[name] = digest
	lastSnapDir := m.lastSnapshotDir
	cb := m.OnChange
	m.mu.Unlock()

	if err := AtomicCopyPreserveMtime(compPath, filepath.Join(m.LatestDir, name)); err != nil {
		return false, err
	}
	if lastSnapDir != "" {
		if info, err := os.Stat(lastSnapDir); err == nil && info.IsDir() {
			_ = AtomicCopyPreserveMtime(compPath, filepath.Join(lastSnapDir, name))
		}
	}
	log.Printf("[barony-backup] Updated companion file %s in latest/ and most recent snapshot", name)
	if cb != nil {
		cb("companion", nil)
	}
	return true, nil
}

// ScanDirectory backs up all valid save files and companion files currently in saveDir.
func (m *Manager) ScanDirectory(saveDir string, force bool) ([]Snapshot, error) {
	entries, err := os.ReadDir(saveDir)
	if err != nil {
		return nil, err
	}
	var snaps []Snapshot
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		full := filepath.Join(saveDir, name)
		if IsBaronySaveFilename(name) {
			snap, err := m.BackupSaveFile(full, force)
			if err == nil && snap != nil {
				snaps = append(snaps, *snap)
			}
		} else if IsCompanionFilename(name) {
			_, _ = m.BackupCompanionFile(full)
		}
	}
	return snaps, nil
}

// ListSnapshots returns all historical snapshots sorted newest-first.
func (m *Manager) ListSnapshots() ([]Snapshot, error) {
	entries, err := os.ReadDir(m.HistoryDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var snaps []Snapshot
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		snapDir := filepath.Join(m.HistoryDir, e.Name())
		var meta SnapshotMeta
		if raw, err := os.ReadFile(filepath.Join(snapDir, "backup_meta.json")); err == nil {
			_ = json.Unmarshal(raw, &meta)
		}
		snaps = append(snaps, Snapshot{
			Name: e.Name(),
			Path: snapDir,
			Meta: meta,
		})
	}
	sort.Slice(snaps, func(i, j int) bool {
		return snaps[i].Name > snaps[j].Name
	})
	return snaps, nil
}

// RestoreSnapshot copies the `.baronysave` file(s) from target (`"latest"`, numeric
// index from ListSnapshots, or snapshot folder name) into targetSaveDir while
// preserving `st_mtime`.  Any existing `.baronysave` in targetSaveDir is copied
// into `pre-restore/` first so nothing can be lost by an accidental restore.
func (m *Manager) RestoreSnapshot(target string, targetSaveDir string) ([]string, *Snapshot, error) {
	if strings.TrimSpace(targetSaveDir) == "" {
		return nil, nil, errors.New("no Barony savegames directory available to restore into")
	}

	var srcDir string
	var chosen *Snapshot

	if target == "" || target == "latest" {
		srcDir = m.LatestDir
		if snaps, err := m.ListSnapshots(); err == nil && len(snaps) > 0 {
			s := snaps[0]
			chosen = &s
		}
	} else {
		snaps, err := m.ListSnapshots()
		if err != nil {
			return nil, nil, err
		}
		if idx, err := strconv.Atoi(target); err == nil && idx >= 0 && idx < len(snaps) {
			s := snaps[idx]
			chosen = &s
			srcDir = s.Path
		} else {
			candidate := filepath.Join(m.HistoryDir, target)
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				srcDir = candidate
				for _, s := range snaps {
					if s.Name == target {
						sc := s
						chosen = &sc
						break
					}
				}
			} else {
				return nil, nil, fmt.Errorf("unknown backup target %q", target)
			}
		}
	}

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, nil, err
	}

	var saveFiles []string
	for _, e := range entries {
		if !e.IsDir() && IsBaronySaveFilename(e.Name()) {
			saveFiles = append(saveFiles, e.Name())
		}
	}
	if len(saveFiles) == 0 {
		return nil, nil, fmt.Errorf("no .baronysave files found in %s", srcDir)
	}

	// Safety copy of any existing saves in targetSaveDir before overwriting.
	preDir := filepath.Join(m.PreRestoreDir, time.Now().Format("2006-01-02_15-04-05"))
	for _, name := range saveFiles {
		dstFile := filepath.Join(targetSaveDir, name)
		if info, err := os.Stat(dstFile); err == nil && !info.IsDir() {
			_ = AtomicCopyPreserveMtime(dstFile, filepath.Join(preDir, name))
		}
	}

	var restored []string
	for _, name := range saveFiles {
		srcFile := filepath.Join(srcDir, name)
		dstFile := filepath.Join(targetSaveDir, name)
		if err := AtomicCopyPreserveMtime(srcFile, dstFile); err != nil {
			return restored, chosen, err
		}
		restored = append(restored, dstFile)
	}
	log.Printf("[barony-backup] Restored %d file(s) from %s -> %s", len(restored), srcDir, targetSaveDir)
	return restored, chosen, nil
}
