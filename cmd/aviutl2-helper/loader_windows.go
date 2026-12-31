//go:build windows

package main

import (
	"fmt"
	"os"
	"syscall"

	"avvvi/internal/ipc"
)

type loadedPlugin struct {
	handle syscall.Handle
	Params []ipc.ParamDescriptor
}

func loadAviUtl2Plugin(path string) (*loadedPlugin, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	h, err := syscall.LoadLibrary(path)
	if err != nil {
		return nil, fmt.Errorf("LoadLibrary(%s): %w", path, err)
	}
	// Probe standard AviUtl2 SDK entrypoints (Filter / Input / Output / Common Plugin).
	exports := []string{"GetFilterPluginTable", "GetFilterTable", "GetInputPluginTable", "GetOutputPluginTable", "InitializePlugin", "RegisterPlugin"}
	found := false
	for _, sym := range exports {
		if _, perr := syscall.GetProcAddress(h, sym); perr == nil {
			found = true
			break
		}
	}
	if !found {
		_ = syscall.FreeLibrary(h)
		return nil, fmt.Errorf("no AviUtl2 plugin entrypoint found in %s", path)
	}
	return &loadedPlugin{
		handle: h,
		Params: []ipc.ParamDescriptor{
			{ID: "strength", Index: 1, Name: "Strength", Type: "slider", Default: 100.0, Min: 0, Max: 100},
		},
	}, nil
}

func (lp *loadedPlugin) Close() {
	if lp != nil && lp.handle != 0 {
		_ = syscall.FreeLibrary(lp.handle)
		lp.handle = 0
	}
}
