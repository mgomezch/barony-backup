//go:build windows

package backup

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

func platformCandidateSaveDirs() []string {
	// On Windows, Barony sets `outputdir = "./"` (`src/game.cpp:7191-7192`),
	// storing `savegames/` directly inside the Barony installation folder.
	var steamRoots []string
	addSteamRoot := func(p string) {
		if p != "" {
			steamRoots = append(steamRoots, p)
		}
	}

	// Read Steam install path from the Windows registry first.
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		if val, _, err := k.GetStringValue("SteamPath"); err == nil {
			addSteamRoot(val)
		}
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		if val, _, err := k.GetStringValue("InstallPath"); err == nil {
			addSteamRoot(val)
		}
		_ = k.Close()
	}

	addSteamRoot(`C:\Program Files (x86)\Steam`)
	addSteamRoot(`C:\Program Files\Steam`)
	addSteamRoot(`D:\Steam`)
	addSteamRoot(`D:\SteamLibrary`)
	addSteamRoot(`E:\Steam`)
	addSteamRoot(`E:\SteamLibrary`)

	var dirs []string
	for _, root := range steamRoots {
		dirs = append(dirs, filepath.Join(root, "steamapps", "common", "Barony", "savegames"))
		vdf := filepath.Join(root, "steamapps", "libraryfolders.vdf")
		for _, lib := range ParseSteamLibraryFoldersVDF(vdf) {
			dirs = append(dirs, filepath.Join(lib, "steamapps", "common", "Barony", "savegames"))
		}
	}

	// Epic Games, GOG, and profile-dir fallbacks.
	dirs = append(dirs,
		`C:\Program Files\Epic Games\Barony\savegames`,
		`C:\Program Files (x86)\Epic Games\Barony\savegames`,
		`C:\Program Files (x86)\GOG Galaxy\Games\Barony\savegames`,
		`C:\GOG Games\Barony\savegames`,
	)
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs,
			filepath.Join(home, ".barony", "savegames"),
			filepath.Join(home, ".barony", "epicgames", "savegames"),
		)
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		dirs = append(dirs, filepath.Join(appData, "Barony", "savegames"))
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		dirs = append(dirs, filepath.Join(localAppData, "Barony", "savegames"))
	}
	return dirs
}
