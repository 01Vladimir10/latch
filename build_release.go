//go:build !latchtest

package main

import (
	"github.com/wailsapp/wails/v2/pkg/runtime"

	"latch/internal/gdrive"
	"latch/internal/platform"
)

// testBuild enables hooks used by the end-to-end tests. Release builds do not
// contain them.
const testBuild = false

var (
	saveFileDialog = runtime.SaveFileDialog
	openFileDialog = runtime.OpenFileDialog
	openBrowser    = platform.OpenBrowser
)

func newGoogle() *gdrive.Google { return realGoogle() }
