//go:build windows

// Setup installs Latch for the current user from a single file. Built without
// the "payload" tag, the same program is the uninstaller that it installs.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// version is set by scripts/build.ps1.
var version = "0.0.0"

const (
	exitFailed    = 1
	exitCancelled = 2
)

func main() {
	// Setup is typically started from the Downloads folder: never load DLLs
	// that happen to lie next to it.
	_ = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32)

	quiet := len(os.Args) == 2 && os.Args[1] == "--quiet"
	run := runInstall
	if len(latchExe) == 0 {
		run = runUninstall
	}
	if len(os.Args) > 1 && !quiet {
		showError(errors.New("the only supported option is --quiet"))
		os.Exit(exitFailed)
	}
	p, err := locate()
	if err == nil {
		err = run(p, quiet)
	}
	switch {
	case errors.Is(err, errCancelled):
		os.Exit(exitCancelled)
	case err != nil:
		if !quiet {
			showError(err)
		}
		os.Exit(exitFailed)
	}
}

func runInstall(p place, quiet bool) error {
	if !quiet {
		heading, action := "Install Latch?", "Install"
		text := "It will be added to your Start menu and opened."
		if nextWindow(p.shellClass, 0) != 0 {
			text = "The Latch that is open now will be closed first. Your accounts and settings stay as they are."
		}
		if _, err := os.Stat(p.app()); err == nil {
			heading, action = fmt.Sprintf("Update Latch to version %s?", version), "Update"
			text = "Latch will close and open again. Your accounts and settings stay as they are."
		}
		if err := confirm(heading, text, action, true); err != nil {
			return err
		}
	}
	if err := install(p, latchExe, uninstallExe, version); err != nil {
		return err
	}
	if quiet {
		return nil
	}
	cmd := exec.Command(p.app())
	cmd.Dir = p.dir
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("Latch is installed but could not be opened: %w", err)
	}
	return cmd.Process.Release()
}

func runUninstall(p place, quiet bool) error {
	if !quiet {
		text := "Your encrypted vault will be kept in:\n" + p.vault +
			"\n\nDelete that folder only if you no longer need the codes in it."
		if err := confirm("Remove Latch from this PC?", text, "Remove", false); err != nil {
			return err
		}
	}
	if err := uninstall(p); err != nil {
		return err
	}
	if !quiet {
		inform("Latch was removed", "Your encrypted vault is still in:\n"+p.vault)
	}
	return nil
}

// place is everything setup touches.
type place struct {
	dir          string // program folder
	shortcut     string // Start menu entry
	uninstallKey string // below HKEY_CURRENT_USER
	runKey       string // start with Windows
	webCache     string // embedded browser's cache
	vault        string // never touched, only mentioned
	temp         string
	shellClass   string // hidden window every running copy has
}

func (p place) app() string         { return filepath.Join(p.dir, "Latch.exe") }
func (p place) uninstaller() string { return filepath.Join(p.dir, "Uninstall.exe") }

func userPlace() (place, error) {
	var dirs [4]string
	for i, id := range []*windows.KNOWNFOLDERID{
		windows.FOLDERID_UserProgramFiles, windows.FOLDERID_Programs, windows.FOLDERID_LocalAppData, windows.FOLDERID_RoamingAppData,
	} {
		d, err := windows.KnownFolderPath(id, windows.KF_FLAG_CREATE)
		if err != nil {
			return place{}, fmt.Errorf("could not find your Windows folders: %w", err)
		}
		dirs[i] = d
	}
	const current = `Software\Microsoft\Windows\CurrentVersion\`
	return place{
		dir:          filepath.Join(dirs[0], "Latch"),
		shortcut:     filepath.Join(dirs[1], "Latch.lnk"),
		uninstallKey: current + `Uninstall\Latch`,
		runKey:       current + `Run`,
		webCache:     filepath.Join(dirs[2], "Latch", "WebView"),
		vault:        filepath.Join(dirs[3], "Latch"),
		temp:         os.TempDir(),
		shellClass:   "LatchShell",
	}, nil
}
