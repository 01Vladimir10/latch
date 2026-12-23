package platform

import (
	"errors"
	"image"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// FindWindow returns this process's top-level window with the given class.
func FindWindow(class string) uintptr {
	var h uintptr
	for {
		h, _, _ = procFindWindowEx.Call(0, h, uintptr(unsafe.Pointer(utf16(class))), 0)
		if h == 0 {
			return 0
		}
		var pid uint32
		windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		if pid == windows.GetCurrentProcessId() {
			return h
		}
	}
}

// Activate brings a window to the foreground.
func Activate(hwnd uintptr) { procSetForegroundWindow.Call(hwnd) }

// Foreground returns the active window. Windows may keep reporting a window
// that has just been hidden.
func Foreground() uintptr {
	r, _, _ := procGetForegroundWindow.Call()
	return r
}

// IsForeground reports whether hwnd is the active window and on screen.
func IsForeground(hwnd uintptr) bool { return onScreen(hwnd) && Foreground() == hwnd }

func onScreen(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	visible, _, _ := procIsWindowVisible.Call(hwnd)
	iconic, _, _ := procIsIconic.Call(hwnd)
	const dwmwaCloaked = 14 // on another virtual desktop, or a suspended store app
	var cloaked uint32
	procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	return visible != 0 && iconic == 0 && cloaked == 0
}

// HandBack passes the keyboard from self to previous or, if that is gone, to
// the next window below. Call it before hiding self: Windows does not reliably
// do this by itself, which would leave the user typing into nothing.
func HandBack(self, previous uintptr) {
	if Foreground() != self {
		return
	}
	if previous != self && onScreen(previous) {
		Activate(previous)
		return
	}
	const next, exStyle, toolWindow, noActivate = 2, ^uintptr(19), 0x80, 0x08000000 // GW_HWNDNEXT, GWL_EXSTYLE (-20)
	for h, _, _ := procGetWindow.Call(self, next); h != 0; h, _, _ = procGetWindow.Call(h, next) {
		style, _, _ := procGetWindowLong.Call(h, exStyle)
		titled, _, _ := procGetWindowTextLength.Call(h)
		if titled != 0 && style&(toolWindow|noActivate) == 0 && onScreen(h) {
			Activate(h)
			return
		}
	}
	desktop, _, _ := procGetShellWindow.Call()
	Activate(desktop)
}

const (
	wdaNone               = 0x00
	wdaExcludeFromCapture = 0x11
)

// ExcludeFromCapture hides a window from screenshots, recordings, screen
// sharing and Windows Recall.
func ExcludeFromCapture(hwnd uintptr, exclude bool) error {
	aff := uintptr(wdaNone)
	if exclude {
		aff = wdaExcludeFromCapture
	}
	if r, _, err := procSetWindowDisplayAff.Call(hwnd, aff); r == 0 {
		return err
	}
	return nil
}

func excludedFromCapture(hwnd uintptr) bool {
	var aff uint32
	r, _, _ := procGetWindowDisplayAff.Call(hwnd, uintptr(unsafe.Pointer(&aff)))
	return r != 0 && aff == wdaExcludeFromCapture
}

type bitmapInfoHeader struct {
	size                         uint32
	width, height                int32
	planes, bitCount             uint16
	compression, sizeImage       uint32
	xPelsPerMeter, yPelsPerMeter int32
	clrUsed, clrImportant        uint32
	colors                       [4]byte
}

// CaptureScreens returns an in-memory image of all monitors as if the window
// self were not there.
func CaptureScreens(self uintptr) (image.Image, error) {
	if self != 0 && !excludedFromCapture(self) {
		if ExcludeFromCapture(self, true) == nil {
			defer ExcludeFromCapture(self, false)
			time.Sleep(150 * time.Millisecond) // let the compositor catch up
		}
	}
	metric := func(i uintptr) int32 { r, _, _ := procGetSystemMetrics.Call(i); return int32(r) }
	x, y, w, h := metric(76), metric(77), metric(78), metric(79) // SM_*VIRTUALSCREEN
	fail := errors.New("Windows did not allow the screen to be read")
	if w <= 0 || h <= 0 {
		return nil, fail
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, fail
	}
	defer procReleaseDC.Call(0, screen)
	dc, _, _ := procCreateCompatibleDC.Call(screen)
	if dc == 0 {
		return nil, fail
	}
	defer procDeleteDC.Call(dc)
	bi := bitmapInfoHeader{width: w, height: -h, planes: 1, bitCount: 32}
	bi.size = 40
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return nil, fail
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(dc, bmp)
	defer procSelectObject.Call(dc, old)
	const srcCopy, captureBlt = 0x00CC0020, 0x40000000
	if r, _, _ := procBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), screen, uintptr(x), uintptr(y), srcCopy|captureBlt); r == 0 {
		return nil, fail
	}
	procGdiFlush.Call()

	// Convert BGRX to luminance directly; colour is irrelevant for QR codes.
	src := unsafe.Slice((*byte)(bits), int(w)*int(h)*4)
	img := image.NewGray(image.Rect(0, 0, int(w), int(h)))
	for i := range img.Pix {
		b, g, r := int(src[i*4]), int(src[i*4+1]), int(src[i*4+2])
		img.Pix[i] = uint8((299*r + 587*g + 114*b) / 1000)
	}
	clear(src)
	return img, nil
}

// IdleTime is how long there has been no keyboard or mouse input anywhere.
func IdleTime() time.Duration {
	info := struct{ size, time uint32 }{size: 8}
	if r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0
	}
	now, _, _ := procGetTickCount.Call()
	return time.Duration(uint32(now)-info.time) * time.Millisecond
}

// OpenBrowser shows a web page in the user's default browser.
func OpenBrowser(address string) error {
	if !strings.HasPrefix(address, "https://") {
		return errors.New("not a web address")
	}
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(address)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}
