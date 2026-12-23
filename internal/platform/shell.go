package platform

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Events are callbacks fired by the Shell. They run on their own goroutine.
type Events struct {
	Open    func() // tray icon clicked or "Open" chosen
	Hotkey  func()
	Lock    func() // "Lock" chosen in the tray menu
	Quit    func()
	Suspend func() // Windows locked, user switched, or going to sleep
}

// Shell owns a hidden window that receives tray, hotkey, clipboard and
// session messages on a dedicated thread.
type Shell struct {
	name           string
	events         Events
	hwnd           uintptr
	icon           uintptr
	taskbarCreated uint32

	mu    sync.Mutex
	queue []func()
	done  chan struct{}
}

const (
	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmNull           = 0x0000
	wmPowerBroadcast = 0x0218
	wmWTSSession     = 0x02B1
	wmHotkey         = 0x0312
	wmLButtonUp      = 0x0202
	wmRButtonUp      = 0x0205
	wmApp            = 0x8000
	msgInvoke        = wmApp + 1
	msgTray          = wmApp + 2

	pbtSuspend = 0x0004

	wtsConsoleDisconnect = 0x2
	wtsRemoteDisconnect  = 0x4
	wtsSessionLogoff     = 0x6
	wtsSessionLock       = 0x7

	hotkeyID = 1

	menuOpen = 1
	menuLock = 2
	menuQuit = 3
)

type wndClassEx struct {
	size, style            uint32
	wndProc                uintptr
	clsExtra, wndExtra     int32
	instance, icon, cursor uintptr
	background             uintptr
	menuName, className    *uint16
	iconSm                 uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

type notifyIconData struct {
	size            uint32
	hwnd            uintptr
	id              uint32
	flags           uint32
	callbackMessage uint32
	icon            uintptr
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            windows.GUID
	balloonIcon     uintptr
}

// StartShell creates the hidden window and tray icon.
func StartShell(name string, ev Events) (*Shell, error) {
	s := &Shell{name: name, events: ev, done: make(chan struct{})}
	ready := make(chan error, 1)
	go s.loop(ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Shell) loop(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)

	class := utf16(s.name + "Shell")
	wc := wndClassEx{className: class, wndProc: windows.NewCallback(s.wndProc)}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		ready <- err
		return
	}
	// A normal (never shown) top-level window: message-only windows do not
	// receive power broadcasts.
	hwnd, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if hwnd == 0 {
		ready <- err
		return
	}
	s.hwnd = hwnd
	if !s.watchSession() {
		go s.retryWatchSession()
	}
	r, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))
	s.taskbarCreated = uint32(r)
	if exe, err := os.Executable(); err == nil {
		procExtractIconEx.Call(uintptr(unsafe.Pointer(utf16(exe))), 0, 0, uintptr(unsafe.Pointer(&s.icon)), 1)
	}
	s.tray(0) // NIM_ADD
	ready <- nil

	var m msg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (s *Shell) watchSession() bool {
	const thisSession = 0
	r, _, _ := procWTSRegisterSession.Call(s.hwnd, thisSession)
	return r != 0
}

// retryWatchSession covers starting together with Windows, when the service
// that reports session locks may not be up yet. Missing it would silently
// disable locking the vault together with Windows.
func (s *Shell) retryWatchSession() {
	for ok := false; !ok; {
		time.Sleep(2 * time.Second)
		if s.invoke(func() { ok = s.watchSession() }) != nil {
			return
		}
	}
}

func (s *Shell) tray(action uintptr) {
	const nifMessage, nifIcon, nifTip = 1, 2, 4
	d := notifyIconData{hwnd: s.hwnd, id: 1, flags: nifMessage | nifIcon | nifTip, callbackMessage: msgTray, icon: s.icon}
	d.size = uint32(unsafe.Sizeof(d))
	copy(d.tip[:len(d.tip)-1], windows.StringToUTF16(s.name))
	procShellNotifyIcon.Call(action, uintptr(unsafe.Pointer(&d)))
}

func fire(fn func()) {
	if fn != nil {
		go fn()
	}
}

func (s *Shell) wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch uint32(message) {
	case msgInvoke:
		s.mu.Lock()
		q := s.queue
		s.queue = nil
		s.mu.Unlock()
		for _, fn := range q {
			fn()
		}
		return 0
	case msgTray:
		switch uint32(lParam) {
		case wmLButtonUp:
			fire(s.events.Open)
		case wmRButtonUp:
			s.menu()
		}
		return 0
	case wmHotkey:
		fire(s.events.Hotkey)
		return 0
	case wmPowerBroadcast:
		if wParam == pbtSuspend && s.events.Suspend != nil {
			s.events.Suspend() // synchronous: must finish before sleep
		}
		return 1
	case wmWTSSession:
		switch wParam {
		case wtsSessionLock, wtsConsoleDisconnect, wtsRemoteDisconnect, wtsSessionLogoff:
			fire(s.events.Suspend)
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		s.tray(2) // NIM_DELETE
		procUnregisterHotKey.Call(hwnd, hotkeyID)
		procWTSUnregisterSession.Call(hwnd)
		procPostQuitMessage.Call(0)
		return 0
	}
	if s.taskbarCreated != 0 && uint32(message) == s.taskbarCreated { // Explorer restarted
		s.tray(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

func (s *Shell) menu() {
	m, _, _ := procCreatePopupMenu.Call()
	if m == 0 {
		return
	}
	defer procDestroyMenu.Call(m)
	const mfSeparator = 0x800
	add := func(id uintptr, label string) {
		procAppendMenu.Call(m, 0, id, uintptr(unsafe.Pointer(utf16(label))))
	}
	add(menuOpen, "Open "+s.name)
	add(menuLock, "Lock vault")
	procAppendMenu.Call(m, mfSeparator, 0, 0)
	add(menuQuit, "Quit")

	var p point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	procSetForegroundWindow.Call(s.hwnd) // so the menu closes on outside clicks
	const rightButton, returnCmd = 0x2, 0x100
	cmd, _, _ := procTrackPopupMenu.Call(m, rightButton|returnCmd, uintptr(p.X), uintptr(p.Y), 0, s.hwnd, 0)
	procPostMessage.Call(s.hwnd, wmNull, 0, 0)
	switch cmd {
	case menuOpen:
		fire(s.events.Open)
	case menuLock:
		fire(s.events.Lock)
	case menuQuit:
		fire(s.events.Quit)
	}
}

// invoke runs fn on the shell thread and waits for it.
func (s *Shell) invoke(fn func()) error {
	finished := make(chan struct{})
	s.mu.Lock()
	s.queue = append(s.queue, func() { defer close(finished); fn() })
	s.mu.Unlock()
	if r, _, err := procPostMessage.Call(s.hwnd, msgInvoke, 0, 0); r == 0 {
		return err
	}
	select {
	case <-finished:
		return nil
	case <-s.done:
		return errors.New("shell stopped")
	}
}

// Hotkeys maps the identifiers offered in settings to key combinations.
var Hotkeys = map[string]struct{ mods, vk uintptr }{
	"alt+shift+o":      {0x1 | 0x4, 'O'},
	"ctrl+shift+space": {0x2 | 0x4, 0x20},
	"ctrl+alt+space":   {0x2 | 0x1, 0x20},
	"ctrl+shift+f12":   {0x2 | 0x4, 0x7B},
}

// ErrHotkeyTaken means another program already uses the shortcut.
var ErrHotkeyTaken = errors.New("that shortcut is already used by another program")

// SetHotkey replaces the global shortcut. An empty or unknown name disables it.
func (s *Shell) SetHotkey(name string) error {
	var result error
	err := s.invoke(func() {
		procUnregisterHotKey.Call(s.hwnd, hotkeyID)
		k, ok := Hotkeys[name]
		if !ok {
			return
		}
		const noRepeat = 0x4000
		if r, _, _ := procRegisterHotKey.Call(s.hwnd, hotkeyID, k.mods|noRepeat, k.vk); r == 0 {
			result = ErrHotkeyTaken
		}
	})
	if err != nil {
		return err
	}
	return result
}

// Close removes the tray icon and stops the thread.
func (s *Shell) Close() {
	procPostMessage.Call(s.hwnd, wmClose, 0, 0)
	<-s.done
}
