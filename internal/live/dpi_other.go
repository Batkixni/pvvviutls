//go:build !windows

package live

type DisplayMonitor struct {
	Index   int  `json:"index"`
	X       int  `json:"x"`
	Y       int  `json:"y"`
	Width   int  `json:"width"`
	Height  int  `json:"height"`
	Primary bool `json:"primary"`
}

func EnablePerMonitorDPIAware() bool       { return false }
func EnumDisplayMonitors() []DisplayMonitor { return nil }
