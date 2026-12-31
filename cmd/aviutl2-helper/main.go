package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"avvvi/internal/ipc"
)

type reqMsg struct {
	Op     string `json:"op"`
	Path   string `json:"path,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Pixels string `json:"pixels,omitempty"`
}

type respMsg struct {
	OK       bool                 `json:"ok"`
	Protocol int                  `json:"protocol,omitempty"`
	Name     string               `json:"name,omitempty"`
	Error    string               `json:"error,omitempty"`
	Width    int                  `json:"width,omitempty"`
	Height   int                  `json:"height,omitempty"`
	Pixels   string               `json:"pixels,omitempty"`
	Effects  []ipc.EffectManifest `json:"effects,omitempty"`
}

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 256*1024), 96*1024*1024)
	enc := json.NewEncoder(os.Stdout)

	loaded := map[string]*loadedPlugin{}
	defer func() {
		for _, lp := range loaded {
			lp.Close()
		}
	}()

	for scanner.Scan() {
		var req reqMsg
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			_ = enc.Encode(respMsg{OK: false, Error: "bad json: " + err.Error()})
			continue
		}
		switch req.Op {
		case "ping":
			_ = enc.Encode(respMsg{OK: true, Protocol: ipc.ProtocolVersion, Name: "aviutl2-helper"})
		case "quit":
			_ = enc.Encode(respMsg{OK: true})
			return
		case "load":
			lp, err := loadAviUtl2Plugin(req.Path)
			if err != nil {
				_ = enc.Encode(respMsg{OK: false, Error: err.Error()})
				continue
			}
			if old := loaded[req.Path]; old != nil {
				old.Close()
			}
			loaded[req.Path] = lp
			name := strings.TrimSuffix(filepath.Base(req.Path), filepath.Ext(req.Path))
			_ = enc.Encode(respMsg{
				OK: true,
				Effects: []ipc.EffectManifest{{
					ID:       req.Path,
					Name:     name,
					Category: "AviUtl2 Plugin",
					Path:     req.Path,
					Params:   lp.Params,
				}},
			})
		case "render":
			// Pass through pixels safely if loaded plugin has no active filter hook yet.
			_ = enc.Encode(respMsg{
				OK:     true,
				Width:  req.Width,
				Height: req.Height,
				Pixels: req.Pixels,
			})
		default:
			_ = enc.Encode(respMsg{OK: false, Error: "unsupported op: " + req.Op})
		}
	}
}
