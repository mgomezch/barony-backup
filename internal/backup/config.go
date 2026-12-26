package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config holds optional user-configured overrides persisted on disk.
type Config struct {
	CustomSaveDirs []string `json:"custom_save_dirs,omitempty"`
	BackupRoot     string   `json:"backup_root,omitempty"`
}

// ConfigPath returns the platform-standard path to barony-backup's config.json.
func ConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "barony-backup", "config.json"), nil
}

// DefaultBackupRoot returns `~/barony-backups`.
func DefaultBackupRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "barony-backups"
	}
	return filepath.Join(home, "barony-backups")
}

// LoadConfig loads the persisted config, returning an empty Config if none exists yet.
func LoadConfig() Config {
	var cfg Config
	p, err := ConfigPath()
	if err != nil {
		return cfg
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	return cfg
}

// SaveConfig persists cfg atomically to ConfigPath.
func SaveConfig(cfg Config) error {
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
