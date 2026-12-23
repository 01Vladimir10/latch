//go:build latchtest

package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"latch/internal/gdrive"
	"latch/internal/gdrive/fakegoogle"
	"latch/internal/platform"
)

const testBuild = true

// Native file dialogs cannot be driven by the test, so it always "chooses"
// the same file of each type.
func chosenFile(filters []runtime.FileFilter) (string, error) {
	return filepath.Join(os.Getenv("LATCH_TEST_DIR"), "chosen"+filepath.Ext(filters[0].Pattern)), nil
}

func saveFileDialog(_ context.Context, o runtime.SaveDialogOptions) (string, error) {
	return chosenFile(o.Filters)
}

func openFileDialog(_ context.Context, o runtime.OpenDialogOptions) (string, error) {
	return chosenFile(o.Filters)
}

// LATCH_TEST_GOOGLE is the address of a fake Google, whose user agrees to
// everything without a browser.
func newGoogle() *gdrive.Google {
	if base := os.Getenv("LATCH_TEST_GOOGLE"); base != "" {
		return gdrive.NewAt(base, fakegoogle.ClientID, fakegoogle.ClientSecret)
	}
	return realGoogle()
}

func openBrowser(address string) error {
	if os.Getenv("LATCH_TEST_GOOGLE") == "" {
		return platform.OpenBrowser(address)
	}
	res, err := http.Get(address)
	if err == nil {
		res.Body.Close()
	}
	return err
}
