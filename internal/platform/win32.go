// Package platform wraps the few Windows features the app needs that the UI
// toolkit does not offer.
package platform

import (
	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	procRegisterClassEx       = user32.NewProc("RegisterClassExW")
	procCreateWindowEx        = user32.NewProc("CreateWindowExW")
	procDestroyWindow         = user32.NewProc("DestroyWindow")
	procDefWindowProc         = user32.NewProc("DefWindowProcW")
	procGetMessage            = user32.NewProc("GetMessageW")
	procTranslateMessage      = user32.NewProc("TranslateMessage")
	procDispatchMessage       = user32.NewProc("DispatchMessageW")
	procPostMessage           = user32.NewProc("PostMessageW")
	procPostQuitMessage       = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	procRegisterHotKey        = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey      = user32.NewProc("UnregisterHotKey")
	procCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	procAppendMenu            = user32.NewProc("AppendMenuW")
	procTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	procDestroyMenu           = user32.NewProc("DestroyMenu")
	procGetCursorPos          = user32.NewProc("GetCursorPos")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow   = user32.NewProc("GetForegroundWindow")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procIsIconic              = user32.NewProc("IsIconic")
	procGetWindow             = user32.NewProc("GetWindow")
	procGetWindowLong         = user32.NewProc("GetWindowLongPtrW")
	procGetWindowTextLength   = user32.NewProc("GetWindowTextLengthW")
	procGetShellWindow        = user32.NewProc("GetShellWindow")
	procDwmGetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
	procFindWindowEx          = user32.NewProc("FindWindowExW")
	procSetWindowDisplayAff   = user32.NewProc("SetWindowDisplayAffinity")
	procGetWindowDisplayAff   = user32.NewProc("GetWindowDisplayAffinity")
	procGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	procGetDC                 = user32.NewProc("GetDC")
	procReleaseDC             = user32.NewProc("ReleaseDC")
	procOpenClipboard         = user32.NewProc("OpenClipboard")
	procCloseClipboard        = user32.NewProc("CloseClipboard")
	procEmptyClipboard        = user32.NewProc("EmptyClipboard")
	procSetClipboardData      = user32.NewProc("SetClipboardData")
	procRegisterClipboardFmt  = user32.NewProc("RegisterClipboardFormatW")
	procGetClipboardSequence  = user32.NewProc("GetClipboardSequenceNumber")
	procGetLastInputInfo      = user32.NewProc("GetLastInputInfo")
	procCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC              = gdi32.NewProc("DeleteDC")
	procCreateDIBSection      = gdi32.NewProc("CreateDIBSection")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procDeleteObject          = gdi32.NewProc("DeleteObject")
	procBitBlt                = gdi32.NewProc("BitBlt")
	procGdiFlush              = gdi32.NewProc("GdiFlush")
	procGlobalAlloc           = kernel32.NewProc("GlobalAlloc")
	procGlobalLock            = kernel32.NewProc("GlobalLock")
	procGlobalUnlock          = kernel32.NewProc("GlobalUnlock")
	procGlobalFree            = kernel32.NewProc("GlobalFree")
	procGetTickCount          = kernel32.NewProc("GetTickCount")
	procSetProcessMitigation  = kernel32.NewProc("SetProcessMitigationPolicy")
	procShellNotifyIcon       = shell32.NewProc("Shell_NotifyIconW")
	procExtractIconEx         = shell32.NewProc("ExtractIconExW")
	procWTSRegisterSession    = wtsapi32.NewProc("WTSRegisterSessionNotification")
	procWTSUnregisterSession  = wtsapi32.NewProc("WTSUnRegisterSessionNotification")
	procWerSetFlags           = kernel32.NewProc("WerSetFlags")
)

type point struct{ X, Y int32 }

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("")
	}
	return p
}
