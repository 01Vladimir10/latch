package platform

import (
	"errors"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var errClipboard = errors.New("the clipboard is in use by another program — try again")

const cfUnicodeText = 13

// CopySecret puts text on the clipboard while asking Windows to keep it out
// of clipboard history (Win+V), cloud sync and clipboard monitors. It returns
// a token for ClearClipboard.
func (s *Shell) CopySecret(text string) (uint32, error) {
	var seq uint32
	var result error
	err := s.invoke(func() {
		if result = s.openClipboard(); result != nil {
			return
		}
		defer func() {
			procCloseClipboard.Call()
			seq = clipboardSequence()
		}()
		procEmptyClipboard.Call()
		zero := []byte{0, 0, 0, 0}
		// The markers go first, so that no listener can see the text alone.
		for _, name := range []string{
			"ExcludeClipboardContentFromMonitorProcessing", "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard",
		} {
			f, _, _ := procRegisterClipboardFmt.Call(uintptr(unsafe.Pointer(utf16(name))))
			if f == 0 || setClipboard(f, zero) != nil {
				result = errClipboard
				procEmptyClipboard.Call()
				return
			}
		}
		u, err := windows.UTF16FromString(text)
		if err != nil {
			result = err
			return
		}
		result = setClipboard(cfUnicodeText, unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2))
		clear(u)
	})
	if err != nil {
		return 0, err
	}
	return seq, result
}

// ClearClipboard empties the clipboard if it still holds what CopySecret put
// there, leaving anything the user copied since untouched.
func (s *Shell) ClearClipboard(token uint32) error {
	var result error
	err := s.invoke(func() {
		if clipboardSequence() != token {
			return
		}
		if result = s.openClipboard(); result != nil {
			return
		}
		defer procCloseClipboard.Call()
		if clipboardSequence() == token {
			procEmptyClipboard.Call()
		}
	})
	if err != nil {
		return err
	}
	return result
}

func clipboardSequence() uint32 {
	r, _, _ := procGetClipboardSequence.Call()
	return uint32(r)
}

func (s *Shell) openClipboard() error {
	for range 20 {
		if r, _, _ := procOpenClipboard.Call(s.hwnd); r != 0 {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	return errClipboard
}

func setClipboard(format uintptr, data []byte) error {
	const moveable = 0x2
	h, _, _ := procGlobalAlloc.Call(moveable, uintptr(len(data)))
	if h == 0 {
		return errClipboard
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return errClipboard
	}
	var written uintptr
	err := windows.WriteProcessMemory(windows.CurrentProcess(), p, &data[0], uintptr(len(data)), &written)
	procGlobalUnlock.Call(h)
	if err != nil {
		procGlobalFree.Call(h)
		return errClipboard
	}
	if r, _, _ := procSetClipboardData.Call(format, h); r == 0 { // on success the system owns h
		procGlobalFree.Call(h)
		return errClipboard
	}
	return nil
}
