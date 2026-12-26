//go:build darwin

package backup

import (
	"os"
	"path/filepath"
)

func platformCandidateSaveDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}

	// On macOS, Barony sets `outputdir` to `$HOME/.barony` (Steam/standalone)
	// or `$HOME/.barony/epicgames` (Epic Games) in `src/game.cpp:7195-7213`.
	dirs := []string{
		filepath.Join(home, ".barony", "savegames"),
		filepath.Join(home, ".barony", "epicgames", "savegames"),
		filepath.Join(home, "Library", "Application Support", "Barony", "savegames"),
	}

	steamRoot := filepath.Join(home, "Library", "Application Support", "Steam")
	dirs = append(dirs, filepath.Join(steamRoot, "steamapps", "common", "Barony", "savegames"))
	for _, lib := range ParseSteamLibraryFoldersVDF(filepath.Join(steamRoot, "steamapps", "libraryfolders.vdf")) {
		dirs = append(dirs, filepath.Join(lib, "steamapps", "common", "Barony", "savegames"))
	}
	return dirs
}
