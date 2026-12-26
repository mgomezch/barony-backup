package backup

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	vdfPathRe   = regexp.MustCompile(`"path"\s+"([^"]+)"`)
	vdfLegacyRe = regexp.MustCompile(`"(\d+)"\s+"([A-Za-z]:\\[^"]+|/[^"]+)"`)
)

// ParseSteamLibraryFoldersVDF extracts all Steam library root paths from a
// Steam `libraryfolders.vdf` file (handling both modern `"path"` entries and
// older numbered entries with escaped backslashes).
func ParseSteamLibraryFoldersVDF(vdfPath string) []string {
	raw, err := os.ReadFile(vdfPath)
	if err != nil {
		return nil
	}
	content := string(raw)
	seen := make(map[string]bool)
	var roots []string
	add := func(p string) {
		p = strings.ReplaceAll(p, `\\`, `\`)
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		key := strings.ToLower(filepath.Clean(p))
		if !seen[key] {
			seen[key] = true
			roots = append(roots, p)
		}
	}

	for _, m := range vdfPathRe.FindAllStringSubmatch(content, -1) {
		add(m[1])
	}
	for _, m := range vdfLegacyRe.FindAllStringSubmatch(content, -1) {
		add(m[2])
	}
	return roots
}

// DiscoverSaveDirs returns all existing Barony `savegames` directories,
// placing any user-specified `customDirs` first and deduplicating results.
func DiscoverSaveDirs(customDirs []string) []string {
	candidates := make([]string, 0, len(customDirs)+16)
	candidates = append(candidates, customDirs...)
	candidates = append(candidates, platformCandidateSaveDirs()...)

	seen := make(map[string]bool)
	var active []string
	for _, dir := range candidates {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			abs = filepath.Clean(dir)
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			continue
		}
		key := canonicalDirKey(abs)
		if !seen[key] {
			seen[key] = true
			active = append(active, abs)
		}
	}
	return active
}

func canonicalDirKey(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return strings.ToLower(filepath.Clean(p))
}
