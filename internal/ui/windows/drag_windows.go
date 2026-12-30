//go:build windows

package windows

import (
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
)

var (
	user32DLL           = syscall.NewLazyDLL("user32.dll")
	procGetCursorPos    = user32DLL.NewProc("GetCursorPos")
	procWindowFromPoint = user32DLL.NewProc("WindowFromPoint")
	procGetAncestor     = user32DLL.NewProc("GetAncestor")
	procGetClientRect   = user32DLL.NewProc("GetClientRect")
	procScreenToClient  = user32DLL.NewProc("ScreenToClient")
	procGetDpiForWindow = user32DLL.NewProc("GetDpiForWindow")
)

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

const gaRoot = 2

// hitTestWindowUnderCursor queries Win32 GetCursorPos + WindowFromPoint + ScreenToClient + GetDpiForWindow
// so dragging an effect across independent floating windows resolves the exact front-most target window
// and exact DIP coordinates regardless of multi-monitor layout or Windows DPI scaling (Zero-CGO!).
func hitTestWindowUnderCursor(candidates map[WindowID]*mygo.Window) (winID WindowID, dipX, dipY, dipW, dipH float32, ok bool) {
	var pt winPoint
	r1, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r1 == 0 {
		return "", 0, 0, 0, 0, false
	}

	// Pack POINT (two int32s) into 64-bit value for WindowFromPoint on amd64
	packed := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
	hwndAtPt, _, _ := procWindowFromPoint.Call(packed)
	if hwndAtPt != 0 {
		if root, _, _ := procGetAncestor.Call(hwndAtPt, gaRoot); root != 0 {
			hwndAtPt = root
		}
	}

	checkWindow := func(id WindowID, w *mygo.Window) (float32, float32, float32, float32, bool) {
		if w == nil || w.IsDestroyed() {
			return 0, 0, 0, 0, false
		}
		hwnd := w.NativeHandle()
		if hwnd == 0 {
			return 0, 0, 0, 0, false
		}
		var cr winRect
		if okR, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&cr))); okR == 0 {
			return 0, 0, 0, 0, false
		}
		local := pt
		if okC, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&local))); okC == 0 {
			return 0, 0, 0, 0, false
		}
		if local.X < 0 || local.Y < 0 || local.X >= cr.Right || local.Y >= cr.Bottom {
			return 0, 0, 0, 0, false
		}
		scale := float32(1.0)
		if err := procGetDpiForWindow.Find(); err == nil {
			if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi >= 96 {
				scale = float32(dpi) / 96.0
			}
		}
		return float32(local.X) / scale, float32(local.Y) / scale, float32(cr.Right) / scale, float32(cr.Bottom) / scale, true
	}

	// First pass: exact front-most window under cursor (respects z-order when windows overlap!)
	if hwndAtPt != 0 {
		for id, w := range candidates {
			if w != nil && !w.IsDestroyed() && w.NativeHandle() == hwndAtPt {
				if lx, ly, lw, lh, inside := checkWindow(id, w); inside {
					return id, lx, ly, lw, lh, true
				}
			}
		}
	}

	// Second pass fallback: check all candidate windows by client bounds
	for id, w := range candidates {
		if lx, ly, lw, lh, inside := checkWindow(id, w); inside {
			return id, lx, ly, lw, lh, true
		}
	}
	return "", 0, 0, 0, 0, false
}
