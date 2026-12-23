//go:build windows && !payload

package main

// Without a payload this program is the uninstaller.
var latchExe, uninstallExe []byte
