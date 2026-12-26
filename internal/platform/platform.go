package platform

import (
	"io"
	"strings"
)

// InstanceLock represents a process-wide single-instance lock.
type InstanceLock interface {
	io.Closer
}

// EscapeAppleScript escapes a string literal for inclusion in AppleScript double quotes.
func EscapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\r\n", `\n`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}
