//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	winRunKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	winRunValName = "BaronyBackup"

	mbOK              = 0x00000000
	mbOKCancel        = 0x00000001
	mbIconQuestion    = 0x00000020
	mbIconInformation = 0x00000040
	mbTopMost         = 0x00040000
	idOK              = 1
)

var (
	user32      = syscall.NewLazyDLL("user32.dll")
	messageBoxW = user32.NewProc("MessageBoxW")
)

type winMutexLock struct {
	handle windows.Handle
}

func (l *winMutexLock) Close() error {
	if l.handle != 0 {
		return windows.CloseHandle(l.handle)
	}
	return nil
}

// AcquireInstanceLock creates a per-session named Windows mutex to prevent duplicate tray icons.
func AcquireInstanceLock(_ string) (InstanceLock, error) {
	name, err := windows.UTF16PtrFromString(`Local\BaronyBackupTraySingleInstance`)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return nil, errors.New("another instance of Barony Backup is already running")
	}
	if err != nil {
		return nil, err
	}
	return &winMutexLock{handle: h}, nil
}

// OpenFolder opens path in Windows File Explorer.
func OpenFolder(path string) error {
	return exec.Command("explorer.exe", filepath.Clean(path)).Start()
}

// Notify is intentionally non-blocking on Windows so automatic saves never steal game focus.
func Notify(_, _ string) {}

func callMessageBox(title, message string, flags uintptr) int {
	tPtr, _ := syscall.UTF16PtrFromString(title)
	mPtr, _ := syscall.UTF16PtrFromString(message)
	ret, _, _ := messageBoxW.Call(
		0,
		uintptr(unsafe.Pointer(mPtr)),
		uintptr(unsafe.Pointer(tPtr)),
		flags,
	)
	return int(ret)
}

// ConfirmDialog shows a native Win32 OK/Cancel dialog.
func ConfirmDialog(title, message, _ string) bool {
	return callMessageBox(title, message, mbOKCancel|mbIconQuestion|mbTopMost) == idOK
}

// InfoDialog shows a native Win32 informational dialog.
func InfoDialog(title, message string) {
	callMessageBox(title, message, mbOK|mbIconInformation|mbTopMost)
}

// PickFolder opens Windows' built-in folder picker via PowerShell with no visible console window.
func PickFolder(prompt string) (string, error) {
	escaped := strings.ReplaceAll(prompt, "'", "''")
	ps := fmt.Sprintf(
		`Add-Type -AssemblyName System.Windows.Forms; `+
			`$f = New-Object System.Windows.Forms.FolderBrowserDialog; `+
			`$f.Description = '%s'; `+
			`if ($f.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { Write-Output $f.SelectedPath }`,
		escaped,
	)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	selected := strings.TrimSpace(string(out))
	if selected == "" {
		return "", errors.New("cancelled")
	}
	return selected, nil
}

// IsAutostartEnabled reports whether BaronyBackup is registered in HKCU\...\Run.
func IsAutostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, winRunKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(winRunValName)
	return err == nil && strings.TrimSpace(val) != ""
}

// SetAutostartEnabled adds or removes BaronyBackup from HKCU\...\Run.
func SetAutostartEnabled(enable bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, winRunKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enable {
		err := k.DeleteValue(winRunValName)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(winRunValName, `"`+exe+`"`)
}
