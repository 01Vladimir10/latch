//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procCoCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	procTaskDialog       = windows.NewLazySystemDLL("comctl32.dll").NewProc("TaskDialogIndirect")
	procMessageBox       = windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW")
	procLoadImage        = windows.NewLazySystemDLL("user32.dll").NewProc("LoadImageW")
	procFindWindowEx     = windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	procPostMessage      = windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
	procGetModuleHandle  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
)

var errCancelled = errors.New("cancelled")

const title = "Latch Setup"

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("?")
	}
	return p
}

// confirm asks a question with one named button and Cancel. It returns
// errCancelled unless the named button was chosen.
func confirm(heading, text, action string, actionIsDefault bool) error {
	const idAction, idCancel = 100, 2
	def := idCancel
	if actionIsDefault {
		def = idAction
	}
	id, err := taskDialog(heading, text, action, idAction, def)
	if err != nil {
		return err
	}
	if id != idAction {
		return errCancelled
	}
	return nil
}

func inform(heading, text string) { _, _ = taskDialog(heading, text, "", 0, 0) }

func showError(err error) {
	const iconError = 0x10
	procMessageBox.Call(0, uintptr(unsafe.Pointer(utf16(err.Error()))), uintptr(unsafe.Pointer(utf16(title))), iconError)
}

func taskDialog(heading, text, action string, idAction, idDefault int) (int, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const (
		useIconHandle, closable, sizeToContent = 0x2, 0x8, 0x1000000
		okButton, cancelButton                 = 0x1, 0x8
		imageIcon, iconSize                    = 1, 48
	)
	module, _, _ := procGetModuleHandle.Call(0)
	icon, _, _ := procLoadImage.Call(module, 1, imageIcon, iconSize, iconSize, 0)

	// TASKDIALOGCONFIG is packed to one byte, which Go structs cannot express.
	var keep runtime.Pinner
	defer keep.Unpin()
	str := func(s string) uint64 {
		p := utf16(s)
		keep.Pin(p)
		return uint64(uintptr(unsafe.Pointer(p)))
	}
	le := binary.LittleEndian
	config := make([]byte, 160)
	le.PutUint32(config[0:], uint32(len(config)))
	flags := uint32(closable | sizeToContent)
	if icon != 0 {
		flags |= useIconHandle
	}
	le.PutUint32(config[20:], flags)
	le.PutUint32(config[24:], okButton)
	le.PutUint64(config[28:], str(title))
	le.PutUint64(config[36:], uint64(icon))
	le.PutUint64(config[44:], str(heading))
	le.PutUint64(config[52:], str(text))
	if action != "" {
		le.PutUint32(config[24:], cancelButton)
		button := make([]byte, 12)
		le.PutUint32(button[0:], uint32(idAction))
		le.PutUint64(button[4:], str(action))
		keep.Pin(&button[0])
		le.PutUint32(config[60:], 1)
		le.PutUint64(config[64:], uint64(uintptr(unsafe.Pointer(&button[0]))))
		le.PutUint32(config[72:], uint32(idDefault))
	}
	if err := procTaskDialog.Find(); err != nil {
		return 0, err
	}
	var chosen int32
	if hr, _, _ := procTaskDialog.Call(uintptr(unsafe.Pointer(&config[0])), uintptr(unsafe.Pointer(&chosen)), 0, 0); int32(hr) < 0 {
		return 0, fmt.Errorf("could not show a window (0x%x)", uint32(hr))
	}
	return int(chosen), nil
}

// nextWindow finds the top-level window of a class that follows after.
func nextWindow(class string, after uintptr) uintptr {
	h, _, _ := procFindWindowEx.Call(0, after, uintptr(unsafe.Pointer(utf16(class))), 0)
	return h
}

func closeWindow(h uintptr) {
	const wmClose = 0x10
	procPostMessage.Call(h, wmClose, 0, 0)
	time.Sleep(300 * time.Millisecond)
}

type comObject struct{ vtbl *[32]uintptr }

func (o *comObject) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.vtbl[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

// createShortcut writes a .lnk file through IShellLinkW.
func createShortcut(link, target, description string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err == nil || err == syscall.Errno(windows.S_FALSE) {
		defer windows.CoUninitialize()
	}
	const (
		queryInterface, release                              = 0, 2
		setDescription, setWorkingDirectory, setPath, saveAs = 7, 9, 20, 6
		inProcess                                            = 1
	)
	com := windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	class, iShellLink, iPersistFile := com, com, com
	class.Data1, iShellLink.Data1, iPersistFile.Data1 = 0x00021401, 0x000214F9, 0x0000010B

	var shell, file *comObject
	if hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&class)), 0, inProcess,
		uintptr(unsafe.Pointer(&iShellLink)), uintptr(unsafe.Pointer(&shell))); int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	defer shell.call(release)
	for method, value := range map[int]string{
		setPath: target, setWorkingDirectory: filepath.Dir(target), setDescription: description,
	} {
		if err := shell.call(method, uintptr(unsafe.Pointer(utf16(value)))); err != nil {
			return err
		}
	}
	if err := shell.call(queryInterface, uintptr(unsafe.Pointer(&iPersistFile)), uintptr(unsafe.Pointer(&file))); err != nil {
		return err
	}
	defer file.call(release)
	return file.call(saveAs, uintptr(unsafe.Pointer(utf16(link))), 1)
}
