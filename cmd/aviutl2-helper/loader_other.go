//go:build !windows

package main

import (
	"fmt"

	"avvvi/internal/ipc"
)

type loadedPlugin struct {
	Params []ipc.ParamDescriptor
}

func loadAviUtl2Plugin(path string) (*loadedPlugin, error) {
	return nil, fmt.Errorf("aviutl2 plugins require Windows")
}

func (lp *loadedPlugin) Close() {}
