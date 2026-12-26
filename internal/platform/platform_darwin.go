//go:build darwin

package platform

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const launchAgentLabel = "ch.mgomez.barony-backup"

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

// OpenFolder opens path in Finder.
func OpenFolder(path string) error {
	return exec.Command("open", path).Start()
}

// Notify displays a non-intrusive macOS notification banner.
func Notify(title, body string) {
	script := fmt.Sprintf(`display notification "%s" with title "%s"`,
		EscapeAppleScript(body), EscapeAppleScript(title))
	_ = exec.Command("osascript", "-e", script).Start()
}

// ConfirmDialog shows a native macOS confirmation dialog and returns true if confirmed.
func ConfirmDialog(title, message, confirmLabel string) bool {
	if confirmLabel == "" {
		confirmLabel = "OK"
	}
	script := fmt.Sprintf(
		`display dialog "%s" with title "%s" buttons {"Cancel", "%s"} default button "%s"`,
		EscapeAppleScript(message),
		EscapeAppleScript(title),
		EscapeAppleScript(confirmLabel),
		EscapeAppleScript(confirmLabel),
	)
	return exec.Command("osascript", "-e", script).Run() == nil
}

// InfoDialog shows a native macOS modal alert.
func InfoDialog(title, message string) {
	script := fmt.Sprintf(
		`display dialog "%s" with title "%s" buttons {"OK"} default button "OK"`,
		EscapeAppleScript(message),
		EscapeAppleScript(title),
	)
	_ = exec.Command("osascript", "-e", script).Run()
}

// PickFolder opens Finder's native folder picker and returns the selected path.
func PickFolder(prompt string) (string, error) {
	script := fmt.Sprintf(`POSIX path of (choose folder with prompt "%s")`, EscapeAppleScript(prompt))
	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func launchAgentPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentLabel+".plist"), nil
}

// IsAutostartEnabled reports whether the macOS LaunchAgent plist is installed.
func IsAutostartEnabled() bool {
	p, err := launchAgentPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// SetAutostartEnabled installs or removes the user LaunchAgent plist.
func SetAutostartEnabled(enable bool) error {
	p, err := launchAgentPath()
	if err != nil {
		return err
	}
	if !enable {
		_ = exec.Command("launchctl", "unload", p).Run()
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	var escapedExe strings.Builder
	if err := xml.EscapeText(&escapedExe, []byte(exe)); err != nil {
		return err
	}

	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>%s</string>
    <key>ProgramArguments</key>
    <array>
        <string>%s</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <false/>
</dict>
</plist>
`, launchAgentLabel, escapedExe.String())

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(plist), 0o644); err != nil {
		return err
	}
	return nil
}
