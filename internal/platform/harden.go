package platform

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Harden reduces what other programs running as the same user can do to this
// process. It must run before any secrets are in memory.
//
// None of this stops malware with administrator rights or a kernel driver.
func Harden() error {
	return errors.Join(restrictProcessAccess(), restrictImageLoads(), excludeHeapFromCrashReports())
}

// restrictProcessAccess replaces the process DACL so that other processes of
// the same user cannot read or write our memory, inject threads or duplicate
// handles. OWNER RIGHTS removes the owner's implicit right to undo that.
func restrictProcessAccess() error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("token user: %w", err)
	}
	const (
		minimal = "0x101001" // SYNCHRONIZE | QUERY_LIMITED_INFORMATION | TERMINATE
		full    = "0x1fffff"
	)
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf(
		"D:P(A;;%s;;;OW)(A;;%s;;;%s)(A;;%s;;;SY)", minimal, minimal, user.User.Sid, full))
	if err != nil {
		return fmt.Errorf("security descriptor: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("dacl: %w", err)
	}
	return windows.SetSecurityInfo(windows.CurrentProcess(), windows.SE_KERNEL_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// restrictImageLoads blocks DLLs from network shares and low-integrity
// locations and prefers System32 over the application folder.
func restrictImageLoads() error {
	const processImageLoadPolicy = 10
	flags := uint32(0b111)
	if r, _, err := procSetProcessMitigation.Call(processImageLoadPolicy, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags)); r == 0 {
		return fmt.Errorf("image load policy: %w", err)
	}
	return nil
}

// excludeHeapFromCrashReports keeps memory contents out of Windows Error
// Reporting.
func excludeHeapFromCrashReports() error {
	const noHeap = 1
	if hr, _, _ := procWerSetFlags.Call(noHeap); hr != 0 {
		return fmt.Errorf("WerSetFlags: 0x%x", hr)
	}
	return nil
}

// ClearWebViewOverrides drops environment variables that could otherwise be
// used to attach a debugger to the embedded browser or swap it out.
func ClearWebViewOverrides() {
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(strings.ToUpper(name), "WEBVIEW2_") {
			os.Unsetenv(name)
		}
	}
}

// HiddenArg starts the app without showing its window.
const HiddenArg = "--hidden"

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// SetAutostart adds or removes the app from the user's startup programs.
func SetAutostart(name string, enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enabled {
		if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(name, `"`+exe+`" `+HiddenArg)
}

// Autostart reports whether this executable is set to start with Windows.
func Autostart(name string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	exe, exeErr := os.Executable()
	return err == nil && exeErr == nil && strings.HasPrefix(strings.ToLower(v), `"`+strings.ToLower(exe)+`"`)
}

// SystemUsesDarkTheme reports whether apps should default to dark mode.
func SystemUsesDarkTheme() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && light == 0
}
