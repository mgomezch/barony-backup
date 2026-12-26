package backup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func sampleSaveJSON(lvl int, name, ts string) []byte {
	return []byte(`{"magic_cookie":"BARONYJSONSAVE","game_name":"` + name + `","timestamp":"` + ts + `","dungeon_lvl":` +
		itoa(lvl) + `,"level_track":0,"multiplayer_type":2,"player_num":1,"gamekey":1797118229,"lobbykey":2710221333,"mapseed":1446886410,"players":[{"stats":{"name":"` + name + `"}}]}`)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func TestBackupDedupMtimeAndSafeRestore(t *testing.T) {
	saveDir := t.TempDir()
	backupDir := t.TempDir()

	savePath := filepath.Join(saveDir, "savegame0_mp.baronysave")
	compPath := filepath.Join(saveDir, "scores_multiplayer.json")

	wantMtime := time.Date(2026, 12, 26, 19, 12, 49, 0, time.UTC)
	if err := os.WriteFile(savePath, sampleSaveJSON(35, "Lady Bacon", "2026-12-26 19-12-49"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(savePath, wantMtime, wantMtime); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(compPath, []byte(`{"scores_list":[{"name":"Lady Bacon"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewManager(backupDir)
	if err != nil {
		t.Fatal(err)
	}

	snap, err := mgr.BackupSaveFile(savePath, false)
	if err != nil {
		t.Fatalf("BackupSaveFile failed: %v", err)
	}
	if snap == nil {
		t.Fatal("expected snapshot to be created")
	}
	if snap.Meta.DungeonLvl != 35 || snap.Meta.GameName != "Lady Bacon" {
		t.Fatalf("unexpected snapshot meta: %+v", snap.Meta)
	}

	// Second call on identical file should deduplicate.
	dup, err := mgr.BackupSaveFile(savePath, false)
	if err != nil {
		t.Fatalf("unexpected error on dedup: %v", err)
	}
	if dup != nil {
		t.Fatalf("expected nil snapshot on duplicate save, got %+v", dup)
	}

	// Verify mtime was preserved in latest/.
	latestInfo, err := os.Stat(filepath.Join(mgr.LatestDir, "savegame0_mp.baronysave"))
	if err != nil {
		t.Fatal(err)
	}
	if !latestInfo.ModTime().UTC().Equal(wantMtime) {
		t.Fatalf("mtime mismatch in latest: got %v want %v", latestInfo.ModTime().UTC(), wantMtime)
	}

	// Simulate overwriting with a newer floor, then restoring floor 35 — existing save must be preserved in pre-restore/.
	if err := os.WriteFile(savePath, sampleSaveJSON(36, "Lady Bacon", "2026-12-26 19-30-00"), 0o644); err != nil {
		t.Fatal(err)
	}
	restored, _, err := mgr.RestoreSnapshot("0", saveDir)
	if err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
	if len(restored) != 1 {
		t.Fatalf("expected 1 restored file, got %d", len(restored))
	}

	// Verify restored file is floor 35 with preserved mtime.
	hdr, err := ValidateBaronySave(savePath)
	if err != nil {
		t.Fatalf("restored save invalid: %v", err)
	}
	if hdr.DungeonLvl != 35 {
		t.Fatalf("expected restored floor 35, got %d", hdr.DungeonLvl)
	}
	restoredInfo, err := os.Stat(savePath)
	if err != nil {
		t.Fatal(err)
	}
	if !restoredInfo.ModTime().UTC().Equal(wantMtime) {
		t.Fatalf("restored mtime mismatch: got %v want %v", restoredInfo.ModTime().UTC(), wantMtime)
	}

	// Verify pre-restore safety backup captured floor 36.
	preEntries, err := os.ReadDir(mgr.PreRestoreDir)
	if err != nil || len(preEntries) == 0 {
		t.Fatalf("expected pre-restore safety backup, err=%v len=%d", err, len(preEntries))
	}
}

func TestValidateRejectsPartialOrCorruptSave(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		data []byte
	}{
		{"empty", []byte{}},
		{"truncated", []byte(`{"magic_cookie":"BARONYJSONSAVE","players":[`)},
		{"wrong_magic", []byte(`{"magic_cookie":"NOPE","players":[{}]}`)},
		{"empty_players", []byte(`{"magic_cookie":"BARONYJSONSAVE","players":[]}`)},
	}
	for _, tc := range cases {
		p := filepath.Join(dir, tc.name+".baronysave")
		if err := os.WriteFile(p, tc.data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ValidateBaronySave(p); err == nil {
			t.Errorf("case %s: expected validation error, got nil", tc.name)
		}
	}
}
