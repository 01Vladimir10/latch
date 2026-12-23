//go:build latchtest

package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const testBuild = true

// Native file dialogs cannot be driven by the test, so it always "chooses"
// the same file.
func testBackupPath() (string, error) {
	return filepath.Join(os.Getenv("LATCH_TEST_DIR"), "chosen.latch"), nil
}

func saveFileDialog(context.Context, runtime.SaveDialogOptions) (string, error) {
	return testBackupPath()
}

func openFileDialog(context.Context, runtime.OpenDialogOptions) (string, error) {
	return testBackupPath()
}
