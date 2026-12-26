//go:build linux

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

type flockLock struct {
	file *os.File
}

func (l *flockLock) Close() error {
	if l.file == nil {
		return nil
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	return l.file.Close()
}

// AcquireInstanceLock ensures only one tray instance runs at a time.
func AcquireInstanceLock(lockDir string) (InstanceLock, error) {
	if err := os.MkdirAll(lockDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(lockDir, ".barony-backup.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errors.New("another instance of Barony Backup is already running")
	}
	return &flockLock{file: f}, nil
}

// OpenFolder opens path with the user's file manager.
func OpenFolder(path string) error {
	return exec.Command("xdg-open", path).Start()
}

// Notify sends a desktop notification if `notify-send` is installed.
func Notify(title, body string) {
	if _, err := exec.LookPath("notify-send"); err == nil {
		_ = exec.Command("notify-send", title, body).Start()
	}
}

// ConfirmDialog prompts via kdialog or zenity when available.
func ConfirmDialog(title, message, _ string) bool {
	if _, err := exec.LookPath("kdialog"); err == nil {
		return exec.Command("kdialog", "--title", title, "--yesno", message).Run() == nil
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		return exec.Command("zenity", "--question", "--title", title, "--text", message).Run() == nil
	}
	return true
}

// InfoDialog displays an alert via kdialog, zenity, or notify-send.
func InfoDialog(title, message string) {
	if _, err := exec.LookPath("kdialog"); err == nil {
		_ = exec.Command("kdialog", "--title", title, "--msgbox", message).Run()
		return
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		_ = exec.Command("zenity", "--info", "--title", title, "--text", message).Run()
		return
	}
	Notify(title, message)
}

// PickFolder opens a directory chooser via kdialog or zenity.
func PickFolder(prompt string) (string, error) {
	if _, err := exec.LookPath("kdialog"); err == nil {
		out, err := exec.Command("kdialog", "--title", prompt, "--getexistingdirectory").Output()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command("zenity", "--file-selection", "--directory", "--title", prompt).Output()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", errors.New("no graphical folder picker (kdialog or zenity) found")
}

func autostartDesktopPath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "autostart", "barony-backup.desktop"), nil
}

// IsAutostartEnabled reports whether the XDG autostart desktop file exists.
func IsAutostartEnabled() bool {
	p, err := autostartDesktopPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// SetAutostartEnabled creates or removes `~/.config/autostart/barony-backup.desktop`.
func SetAutostartEnabled(enable bool) error {
	p, err := autostartDesktopPath()
	if err != nil {
		return err
	}
	if !enable {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Barony Backup
Comment=Automatic save backup for Barony
Exec=%q tray
Terminal=false
X-GNOME-Autostart-enabled=true
`, exe)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o644)
}
