package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"

	"avvvi/internal/param"
	"avvvi/internal/websource"
)

type reqMsg struct {
	Op           string                 `json:"op"`
	ManifestPath string                 `json:"manifest_path,omitempty"`
	Width        int                    `json:"width,omitempty"`
	Height       int                    `json:"height,omitempty"`
	Frame        int                    `json:"frame,omitempty"`
	Time         float64                `json:"time,omitempty"`
	TriggerID    string                 `json:"trigger_id,omitempty"`
	Params       map[string]param.Value `json:"params,omitempty"`
}

type respMsg struct {
	OK       bool                     `json:"ok"`
	Protocol int                      `json:"protocol,omitempty"`
	Name     string                   `json:"name,omitempty"`
	Error    string                   `json:"error,omitempty"`
	Manifest *websource.Manifest      `json:"manifest,omitempty"`
	Width    int                      `json:"width,omitempty"`
	Height   int                      `json:"height,omitempty"`
	Pixels   string                   `json:"pixels,omitempty"`
	Events   []websource.EmittedEvent `json:"events,omitempty"`
}

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 256*1024), 64*1024*1024)
	enc := json.NewEncoder(os.Stdout)

	var worker *websource.WebWorker
	defer func() {
		if worker != nil {
			worker.Close()
		}
	}()

	var frameBuf []byte

	for scanner.Scan() {
		var req reqMsg
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			_ = enc.Encode(respMsg{OK: false, Error: "bad json: " + err.Error()})
			continue
		}
		switch req.Op {
		case "ping":
			_ = enc.Encode(respMsg{OK: true, Protocol: 1, Name: "web-helper"})
		case "load":
			if worker != nil {
				worker.Close()
				worker = nil
			}
			mf, entry, err := websource.LoadManifest(req.ManifestPath)
			if err != nil {
				_ = enc.Encode(respMsg{OK: false, Error: err.Error()})
				continue
			}
			w := websource.NewWebWorker(mf, entry)
			if err := w.Start(context.Background()); err != nil {
				_ = enc.Encode(respMsg{OK: false, Error: err.Error()})
				continue
			}
			worker = w
			_ = enc.Encode(respMsg{OK: true, Manifest: mf})
		case "render":
			if worker == nil {
				_ = enc.Encode(respMsg{OK: false, Error: "web source not loaded"})
				continue
			}
			w, h := req.Width, req.Height
			if w <= 0 {
				w = worker.Width
			}
			if h <= 0 {
				h = worker.Height
			}
			need := w * h * 4
			if len(frameBuf) < need {
				frameBuf = make([]byte, need)
			}
			if err := worker.RenderFrame(w, h, req.Frame, req.Time, req.Params, frameBuf[:need]); err != nil {
				_ = enc.Encode(respMsg{OK: false, Error: err.Error()})
				continue
			}
			_ = enc.Encode(respMsg{
				OK:     true,
				Width:  w,
				Height: h,
				Pixels: base64.StdEncoding.EncodeToString(frameBuf[:need]),
				Events: worker.LastEvents(),
			})
		case "trigger":
			if worker == nil {
				_ = enc.Encode(respMsg{OK: false, Error: "web source not loaded"})
				continue
			}
			evs, err := worker.Trigger(req.TriggerID)
			if err != nil {
				_ = enc.Encode(respMsg{OK: false, Error: err.Error()})
				continue
			}
			_ = enc.Encode(respMsg{OK: true, Events: evs})
		case "quit":
			_ = enc.Encode(respMsg{OK: true})
			return
		default:
			_ = enc.Encode(respMsg{OK: false, Error: "unsupported op: " + req.Op})
		}
	}
}
