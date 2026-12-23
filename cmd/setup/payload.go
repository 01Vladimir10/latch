//go:build windows && payload

package main

import _ "embed"

// Both files are put there by scripts/build.ps1.
var (
	//go:embed payload/Latch.exe
	latchExe []byte
	//go:embed payload/Uninstall.exe
	uninstallExe []byte
)
