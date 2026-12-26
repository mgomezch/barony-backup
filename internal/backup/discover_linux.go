//go:build linux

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

	dirs := []string{
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".barony", "savegames"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".barony", "epicgames", "savegames"),
		filepath.Join(home, ".barony", "savegames"),
		filepath.Join(home, ".barony", "epicgames", "savegames"),
		filepath.Join(home, ".local", "share", "barony", "savegames"),
	}

	steamRoots := []string{
		filepath.Join(home, ".local", "share", "Steam"),
		filepath.Join(home, ".steam", "steam"),
		filepath.Join(home, ".var", "app", "com.valvesoftware.Steam", ".local", "share", "Steam"),
	}
	for _, root := range steamRoots {
		dirs = append(dirs, filepath.Join(root, "steamapps", "common", "Barony", "savegames"))
		for _, lib := range ParseSteamLibraryFoldersVDF(filepath.Join(root, "steamapps", "libraryfolders.vdf")) {
			dirs = append(dirs, filepath.Join(lib, "steamapps", "common", "Barony", "savegames"))
		}
	}
	return dirs
}
