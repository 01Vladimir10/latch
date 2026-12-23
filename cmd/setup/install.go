//go:build windows

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runValue = "Latch" // the name the app uses for "start with Windows"

// install is also how updates work. The new files are complete on disk before
// the old ones are replaced.
func install(p place, app, uninstaller []byte, version string) error {
	if len(app) == 0 || len(uninstaller) == 0 {
		return errors.New("this setup file is incomplete")
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return fmt.Errorf("could not create the program folder: %w", err)
	}
	newApp, err := stage(p.dir, app)
	if err != nil {
		return err
	}
	defer os.Remove(newApp)
	newUninstaller, err := stage(p.dir, uninstaller)
	if err != nil {
		return err
	}
	defer os.Remove(newUninstaller)

	if err := stop(p); err != nil {
		return err
	}
	if err := retry(func() error { return os.Rename(newApp, p.app()) }); err != nil {
		return fmt.Errorf("could not replace Latch: %w", err)
	}
	if err := retry(func() error { return os.Rename(newUninstaller, p.uninstaller()) }); err != nil {
		return fmt.Errorf("could not write the uninstaller: %w", err)
	}
	if err := createShortcut(p.shortcut, p.app(), "Two-factor codes on your desktop"); err != nil {
		return fmt.Errorf("could not add Latch to the Start menu: %w", err)
	}
	if err := register(p, version, len(app)+len(uninstaller)); err != nil {
		return fmt.Errorf("could not add Latch to the list of installed apps: %w", err)
	}
	return nil
}

// uninstall removes what install and the app created, except the vault. Files
// it does not know are left alone.
func uninstall(p place) error {
	if err := stop(p); err != nil {
		return err
	}
	if err := retry(func() error { return remove(p.app()) }); err != nil {
		return fmt.Errorf("could not remove Latch: %w", err)
	}
	if err := remove(p.shortcut); err != nil {
		return fmt.Errorf("could not remove the Start menu entry: %w", err)
	}
	if err := removeAutostart(p); err != nil {
		return fmt.Errorf("could not remove the startup entry: %w", err)
	}
	// The browser processes need a moment to let go of their files. A leftover
	// cache holds nothing private and is not worth failing for.
	if retry(func() error { return os.RemoveAll(p.webCache) }) == nil {
		_ = os.Remove(filepath.Dir(p.webCache)) // only succeeds when empty
	}

	// Windows cannot delete a running program but can move it, so the
	// uninstaller steps out of the folder. Temp is cleaned up by Windows.
	_ = os.Chdir(p.temp)
	if err := os.Rename(p.uninstaller(), filepath.Join(p.temp, "latch-uninstall.exe")); err != nil {
		_ = remove(p.uninstaller())
	}
	_ = os.Remove(p.dir)

	err := registry.DeleteKey(registry.CURRENT_USER, p.uninstallKey)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("could not remove Latch from the list of installed apps: %w", err)
	}
	return nil
}

// stage writes data to a new file next to its destination.
func stage(dir string, data []byte) (name string, err error) {
	f, err := os.CreateTemp(dir, "setup-*.tmp")
	if err != nil {
		return "", fmt.Errorf("could not write to the program folder: %w", err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(f.Name())
		return "", fmt.Errorf("could not write to the program folder: %w", err)
	}
	return f.Name(), nil
}

func remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// retry waits out virus scanners and exiting processes.
func retry(f func() error) error {
	var err error
	for range 25 {
		if err = f(); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// stop ends every running Latch. That includes copies started from elsewhere:
// only one can run at a time, so the installed one could not open otherwise.
// The app saves every change immediately, so this cannot lose data.
func stop(p place) error {
	failed := func(err error) error {
		return fmt.Errorf("Latch is running and could not be closed. Quit it from the tray icon and try again: %w", err)
	}
	for h := nextWindow(p.shellClass, 0); h != 0; h = nextWindow(p.shellClass, 0) {
		var pid uint32
		windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		closeWindow(h) // removes the tray icon
		if err := stopProcess(pid, nil); err != nil {
			return failed(err)
		}
	}
	exe := p.app()
	want, err := os.Stat(exe)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), filepath.Base(exe)) {
			continue
		}
		if err := stopProcess(entry.ProcessID, want); err != nil {
			return failed(err)
		}
	}
	return nil
}

// stopProcess ends a process, if it runs the file want (nil means any).
func stopProcess(pid uint32, want os.FileInfo) error {
	const access = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_TERMINATE | windows.SYNCHRONIZE
	h, err := windows.OpenProcess(access, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // already gone
	} else if err != nil {
		if want == nil {
			return err
		}
		return nil // another user's
	}
	defer windows.CloseHandle(h)
	if want != nil {
		buf := make([]uint16, windows.MAX_LONG_PATH)
		n := uint32(len(buf))
		if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
			return nil
		}
		if got, err := os.Stat(windows.UTF16ToString(buf[:n])); err != nil || !os.SameFile(got, want) {
			return nil // an unrelated program with the same name
		}
	}
	if err := windows.TerminateProcess(h, 0); err != nil {
		return err
	}
	if r, err := windows.WaitForSingleObject(h, 5000); r != windows.WAIT_OBJECT_0 {
		return errors.Join(errors.New("it did not exit"), err)
	}
	return nil
}

// register makes the app show up in Settings → Apps.
func register(p place, version string, size int) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, p.uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	quoted := `"` + p.uninstaller() + `"`
	for name, value := range map[string]string{
		"DisplayName":          "Latch",
		"DisplayVersion":       version,
		"DisplayIcon":          p.app(),
		"Publisher":            "Latch",
		"InstallLocation":      p.dir,
		"InstallDate":          time.Now().Format("20060102"),
		"UninstallString":      quoted,
		"QuietUninstallString": quoted + " --quiet",
	} {
		if err := k.SetStringValue(name, value); err != nil {
			return err
		}
	}
	for name, value := range map[string]uint32{"NoModify": 1, "NoRepair": 1, "EstimatedSize": uint32(size / 1024)} {
		if err := k.SetDWordValue(name, value); err != nil {
			return err
		}
	}
	return nil
}

// removeAutostart deletes the startup entry if it starts this installation.
func removeAutostart(p place) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, p.runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	if err != nil || !strings.HasPrefix(strings.ToLower(v), `"`+strings.ToLower(p.app())+`"`) {
		return nil
	}
	return k.DeleteValue(runValue)
}
