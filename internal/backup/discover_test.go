package backup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSteamLibraryFoldersVDF(t *testing.T) {
	vdf := `"libraryfolders"
{
	"0"
	{
		"path"		"C:\\Program Files (x86)\\Steam"
		"label"		""
	}
	"1"
	{
		"path"		"D:\\SteamLibrary"
		"label"		"Games"
	}
}
`
	p := filepath.Join(t.TempDir(), "libraryfolders.vdf")
	if err := os.WriteFile(p, []byte(vdf), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ParseSteamLibraryFoldersVDF(p)
	if len(got) != 2 {
		t.Fatalf("expected 2 library roots, got %d: %v", len(got), got)
	}
	if got[0] != `C:\Program Files (x86)\Steam` {
		t.Errorf("unexpected root[0]: %q", got[0])
	}
	if got[1] != `D:\SteamLibrary` {
		t.Errorf("unexpected root[1]: %q", got[1])
	}
}
