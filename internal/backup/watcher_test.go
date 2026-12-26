package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcherHandlesNonAtomicChunkedWriteAndPartyWipeDelete(t *testing.T) {
	saveDir := t.TempDir()
	backupDir := t.TempDir()

	mgr, err := NewManager(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := NewWatcher(mgr, []string{saveDir})
	if err != nil {
		t.Fatal(err)
	}
	w.DebounceDelay = 60 * time.Millisecond
	w.StabilityDelay = 40 * time.Millisecond
	w.PollInterval = 200 * time.Millisecond
	w.DisableAutoDiscover = true

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		_ = w.Run(ctx)
		close(done)
	}()

	time.Sleep(80 * time.Millisecond)

	// Simulate Barony's non-atomic write: truncate to 0, write half JSON, pause, write remainder, close.
	savePath := filepath.Join(saveDir, "savegame0_mp.baronysave")
	full := sampleSaveJSON(35, "Jacinto Alcachofa", "2026-12-26 19-12-49")
	f, err := os.OpenFile(savePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(full[:len(full)/2]); err != nil {
		t.Fatal(err)
	}
	_ = f.Sync()
	time.Sleep(90 * time.Millisecond)
	if _, err := f.Write(full[len(full)/2:]); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	// Wait for watcher to capture the completed save.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snaps, _ := mgr.ListSnapshots()
		if len(snaps) == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	snaps, err := mgr.ListSnapshots()
	if err != nil || len(snaps) != 1 {
		t.Fatalf("expected 1 snapshot after chunked write, got %d (err=%v)", len(snaps), err)
	}

	// Simulate party wipe: write scores_multiplayer.json and delete savegame0_mp.baronysave.
	scoresPath := filepath.Join(saveDir, "scores_multiplayer.json")
	if err := os.WriteFile(scoresPath, []byte(`{"scores_list":[{"name":"Jacinto Alcachofa","dungeonlevel":35}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(savePath); err != nil {
		t.Fatal(err)
	}

	// Wait for death-time scores_multiplayer.json to be archived.
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(mgr.LatestDir, "scores_multiplayer.json")); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Verify both the deleted save backup and the death-time score file exist safely.
	if _, err := ValidateBaronySave(filepath.Join(mgr.LatestDir, "savegame0_mp.baronysave")); err != nil {
		t.Fatalf("backed-up save was lost or invalid after delete: %v", err)
	}
	if err := ValidateCompanionJSON(filepath.Join(snaps[0].Path, "scores_multiplayer.json")); err != nil {
		t.Fatalf("death-time scores_multiplayer.json not archived into latest snapshot: %v", err)
	}

	cancel()
	<-done
}
