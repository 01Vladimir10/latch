//go:build windows

package main

import "path/filepath"

const testKey = `Software\LatchSetupTest`

// testPlace keeps everything below root and testKey.
func testPlace(root string) place {
	return place{
		dir:          filepath.Join(root, "Programs", "Latch"),
		shortcut:     filepath.Join(root, "Latch.lnk"),
		uninstallKey: testKey + `\Uninstall`,
		runKey:       testKey + `\Run`,
		webCache:     filepath.Join(root, "Local", "Latch", "WebView"),
		vault:        filepath.Join(root, "Roaming", "Latch"),
		temp:         root,
		shellClass:   "LatchSetupTestShell",
	}
}
