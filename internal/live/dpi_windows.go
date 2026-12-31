//go:build windows

package live

import (
	"syscall"
	"unsafe"
)

// DisplayMonitor describes a physical Windows monitor for borderless fullscreen Projection output.
type DisplayMonitor struct {
	Index   int    `json:"index"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Primary bool   `json:"primary"`
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

// EnablePerMonitorDPIAware locks the process into Per-Monitor DPI Aware v2 so Windows 125%/150%
// display scaling never crops or blurs external fullscreen projection windows.
func EnablePerMonitorDPIAware() bool {
	u32 := syscall.NewLazyDLL("user32.dll")
	proc := u32.NewProc("SetProcessDpiAwarenessContext")
	if proc.Find() != nil {
		return false
	}
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	const perMonitorAwareV2 = ^uintptr(3)
	r, _, _ := proc.Call(perMonitorAwareV2)
	return r != 0
}

// EnumDisplayMonitors enumerates all attached physical displays (primary + external projectors).
func EnumDisplayMonitors() []DisplayMonitor {
	u32 := syscall.NewLazyDLL("user32.dll")
	enumProc := u32.NewProc("EnumDisplayMonitors")
	infoProc := u32.NewProc("GetMonitorInfoW")
	if enumProc.Find() != nil || infoProc.Find() != nil {
		return nil
	}
	var list []DisplayMonitor
	cb := syscall.NewCallback(func(hMon, hdc uintptr, rect *winRect, lparam uintptr) uintptr {
		var mi monitorInfo
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		if ok, _, _ := infoProc.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			list = append(list, DisplayMonitor{
				Index:   len(list),
				X:       int(mi.RcMonitor.Left),
				Y:       int(mi.RcMonitor.Top),
				Width:   int(mi.RcMonitor.Right - mi.RcMonitor.Left),
				Height:  int(mi.RcMonitor.Bottom - mi.RcMonitor.Top),
				Primary: (mi.DwFlags & 1) != 0,
			})
		}
		return 1
	})
	_, _, _ = enumProc.Call(0, 0, cb, 0)
	return list
}
