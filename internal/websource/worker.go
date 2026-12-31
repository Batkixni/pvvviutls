package websource

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"avvvi/internal/ipc"
	"avvvi/internal/param"
	"avvvi/internal/procjob"
)

// EmittedEvent is an outbound event dispatched from page JS via `window.pvv.emit(event, payload)`.
type EmittedEvent struct {
	Event   string `json:"event"`
	Payload any    `json:"payload"`
}

// WebWorker supervises an out-of-process transparent headless Chromium/Edge (WebView2 engine)
// instance bound to Windows Job Object, with crash isolation, deterministic virtual clock stepping,
// and a strict frame-ready timeout circuit breaker.
type WebWorker struct {
	mu sync.Mutex

	Manifest  *Manifest
	EntryPath string
	Width     int
	Height    int

	state      ipc.WorkerState
	lastError  string
	restarts   int
	cmd        *exec.Cmd
	profileDir string
	ws         *minimalWSConn
	nextID     int
	lastEvents []EmittedEvent
}

// ResolveBrowserBinary locates Windows Edge (WebView2 Chromium engine) or Chrome on disk.
func ResolveBrowserBinary() string {
	candidates := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	for _, name := range []string{"msedge", "chrome", "chromium"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// NewWebWorker constructs a supervised offscreen Web Source worker for manifest + entryPath.
func NewWebWorker(mf *Manifest, entryPath string) *WebWorker {
	w, h := 1920, 1080
	if mf != nil {
		if mf.Width > 0 {
			w = mf.Width
		}
		if mf.Height > 0 {
			h = mf.Height
		}
	}
	return &WebWorker{
		Manifest:  mf,
		EntryPath: entryPath,
		Width:     w,
		Height:    h,
		state:     ipc.StateStopped,
	}
}

// State returns live crash-isolation status, last error, and restart count.
func (w *WebWorker) State() (ipc.WorkerState, string, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state, w.lastError, w.restarts
}

// PID returns the active headless browser child process PID (or 0 if stopped).
func (w *WebWorker) PID() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd != nil && w.cmd.Process != nil {
		return w.cmd.Process.Pid
	}
	return 0
}

// LastEvents returns outbound events emitted via `window.pvv.emit()` on the latest frame.
func (w *WebWorker) LastEvents() []EmittedEvent {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]EmittedEvent(nil), w.lastEvents...)
}

var devToolsWSRegex = regexp.MustCompile(`DevTools listening on (ws://[^\s]+)`)

// Start launches the out-of-process transparent headless WebView2/Edge engine, injects `window.pvv`,
// configures transparent alpha background (`a=0`), and loads EntryPath cleanly.
func (w *WebWorker) Start(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.stopLocked()
	w.lastError = ""

	bin := ResolveBrowserBinary()
	if bin == "" {
		w.state = ipc.StateCrashed
		w.lastError = "Edge/Chromium runtime not found"
		return fmt.Errorf("%s", w.lastError)
	}

	profDir, err := os.MkdirTemp("", "pvv_web_profile_*")
	if err != nil {
		w.state = ipc.StateCrashed
		w.lastError = err.Error()
		return err
	}
	w.profileDir = profDir

	args := []string{
		"--headless=new",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-background-networking",
		"--disable-background-timer-throttling",
		"--disable-backgrounding-occluded-windows",
		"--disable-renderer-backgrounding",
		"--run-all-compositor-stages-before-draw",
		"--disable-gpu-vsync",
		"--enable-begin-frame-control",
		"--disable-sync",
		"--mute-audio",
		"--hide-scrollbars",
		"--allow-file-access-from-files",
		"--remote-debugging-port=0",
		"--user-data-dir=" + profDir,
		fmt.Sprintf("--window-size=%d,%d", w.Width, w.Height),
		"about:blank",
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	procjob.ConfigureHidden(cmd)
	var stderrBuf bytes.Buffer
	var stderrMu sync.Mutex
	cmd.Stderr = &lockedWriter{mu: &stderrMu, buf: &stderrBuf}

	if err := cmd.Start(); err != nil {
		w.state = ipc.StateCrashed
		w.lastError = err.Error()
		w.stopLocked()
		return err
	}
	_ = procjob.AssignProcess(cmd)
	w.cmd = cmd

	// Poll stderr for DevTools WebSocket URL (typically ready within ~300ms).
	var browserWS string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		stderrMu.Lock()
		s := stderrBuf.String()
		stderrMu.Unlock()
		if m := devToolsWSRegex.FindStringSubmatch(s); len(m) >= 2 {
			browserWS = m[1]
			break
		}
		time.Sleep(35 * time.Millisecond)
	}
	if browserWS == "" {
		w.state = ipc.StateCrashed
		w.lastError = "timed out waiting for headless browser DevTools endpoint"
		w.stopLocked()
		return fmt.Errorf("%s", w.lastError)
	}

	// Discover the page target WebSocket URL via http://127.0.0.1:<port>/json/list.
	u, err := url.Parse(browserWS)
	if err != nil {
		w.state = ipc.StateCrashed
		w.lastError = err.Error()
		w.stopLocked()
		return err
	}
	pageWS, err := fetchPageTargetWS(u.Host)
	if err != nil {
		w.state = ipc.StateCrashed
		w.lastError = err.Error()
		w.stopLocked()
		return err
	}

	ws, err := dialMinimalWS(pageWS, 5*time.Second)
	if err != nil {
		w.state = ipc.StateCrashed
		w.lastError = err.Error()
		w.stopLocked()
		return err
	}
	w.ws = ws

	// Enable Page & Runtime domains, set exact viewport & transparent alpha background (a=0)!
	det := w.Manifest == nil || w.Manifest.Mode == ModeDeterministic
	if _, err := w.cdpCallLocked("Page.enable", nil, 5*time.Second); err != nil {
		w.markCrashedLocked(err)
		return err
	}
	if _, err := w.cdpCallLocked("Runtime.enable", nil, 5*time.Second); err != nil {
		w.markCrashedLocked(err)
		return err
	}
	_, _ = w.cdpCallLocked("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true}, 5*time.Second)
	if _, err := w.cdpCallLocked("Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             w.Width,
		"height":            w.Height,
		"deviceScaleFactor": 1,
		"mobile":            false,
	}, 5*time.Second); err != nil {
		w.markCrashedLocked(err)
		return err
	}
	if w.Manifest == nil || w.Manifest.IsTransparent() {
		if _, err := w.cdpCallLocked("Emulation.setDefaultBackgroundColorOverride", map[string]any{
			"color": map[string]any{"r": 0, "g": 0, "b": 0, "a": 0},
		}, 5*time.Second); err != nil {
			w.markCrashedLocked(err)
			return err
		}
	}
	// Inject `window.pvv` JS bridge & deterministic RAF/clock hijack BEFORE page scripts execute!
	if _, err := w.cdpCallLocked("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": BridgePreludeJS(det),
	}, 5*time.Second); err != nil {
		w.markCrashedLocked(err)
		return err
	}

	// Navigate to local file:// URL of EntryPath and wait for document readyState == complete.
	fileURL := "file:///" + strings.TrimPrefix(filepath.ToSlash(w.EntryPath), "/")
	if _, err := w.cdpCallLocked("Page.navigate", map[string]any{"url": fileURL}, 5*time.Second); err != nil {
		w.markCrashedLocked(err)
		return err
	}
	waitStart := time.Now()
	for time.Since(waitStart) < 5*time.Second {
		res, rerr := w.cdpCallLocked("Runtime.evaluate", map[string]any{
			"expression":    "document.readyState === 'complete' && !!window.pvv",
			"returnByValue": true,
		}, 2*time.Second)
		if rerr == nil && strings.Contains(string(res), `"value":true`) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	w.state = ipc.StateRunning
	return nil
}

// Reload restarts a crashed or stopped WebWorker cleanly.
func (w *WebWorker) Reload(ctx context.Context) error {
	w.mu.Lock()
	w.restarts++
	w.mu.Unlock()
	return w.Start(ctx)
}

// Trigger invokes `window.pvv.onTrigger(id)` inside the page and returns emitted events.
func (w *WebWorker) Trigger(triggerID string) ([]EmittedEvent, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state != ipc.StateRunning || w.ws == nil {
		return nil, fmt.Errorf("web worker unavailable (%s)", w.state)
	}
	idJSON, _ := json.Marshal(triggerID)
	expr := fmt.Sprintf("window.pvv ? window.pvv._dispatchTrigger(%s) : []", string(idJSON))
	raw, err := w.cdpCallLocked("Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
	}, w.frameTimeout())
	if err != nil {
		w.markCrashedLocked(err)
		return nil, err
	}
	evs := parseEmittedEvents(raw)
	w.lastEvents = evs
	return evs, nil
}

// RenderFrame steps the web page deterministically to (params, frame, timeSec), awaits frameReady
// (protected by the FrameTimeoutMS circuit breaker), and captures transparent RGBA8 pixels into dst!
func (w *WebWorker) RenderFrame(width, height int, frame int, timeSec float64, params map[string]param.Value, dst []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state != ipc.StateRunning || w.ws == nil {
		return fmt.Errorf("web worker unavailable (%s)", w.state)
	}
	timeout := w.frameTimeout()

	if width > 0 && height > 0 && (width != w.Width || height != w.Height) {
		w.Width = width
		w.Height = height
		if _, err := w.cdpCallLocked("Emulation.setDeviceMetricsOverride", map[string]any{
			"width":             width,
			"height":            height,
			"deviceScaleFactor": 1,
			"mobile":            false,
		}, timeout); err != nil {
			w.markCrashedLocked(err)
			return err
		}
	}

	jsParams := flattenParamsForJS(params)
	pJSON, _ := json.Marshal(jsParams)
	expr := fmt.Sprintf("window.pvv ? window.pvv._stepFrame(%s, %d, %.9f) : []", string(pJSON), frame, timeSec)
	stepRaw, err := w.cdpCallLocked("Runtime.evaluate", map[string]any{
		"expression":    expr,
		"awaitPromise":  true,
		"returnByValue": true,
	}, timeout)
	if err != nil {
		w.markCrashedLocked(err)
		return fmt.Errorf("web frame step timeout/error: %w", err)
	}
	w.lastEvents = parseEmittedEvents(stepRaw)

	// Capture transparent surface PNG -> decode straight to RGBA8!
	// With --enable-begin-frame-control, HeadlessExperimental.beginFrame synchronously commits
	// the exact DOM paint & returns the PNG in a single deterministic round-trip with zero vsync stalls!
	captureTimeout := timeout
	if captureTimeout < 8*time.Second {
		captureTimeout = 8 * time.Second
	}
	var pngB64 string
	if bfRaw, berr := w.cdpCallLocked("HeadlessExperimental.beginFrame", map[string]any{
		"frameTimeTicks": 1000.0 + timeSec*1000.0 + float64(frame)*16.6667,
		"interval":       16.6667,
		"screenshot": map[string]any{
			"format":           "png",
			"optimizeForSpeed": true,
		},
	}, captureTimeout); berr == nil {
		var bf struct {
			ScreenshotData string `json:"screenshotData"`
		}
		if json.Unmarshal(bfRaw, &bf) == nil && bf.ScreenshotData != "" {
			pngB64 = bf.ScreenshotData
		}
	}
	if pngB64 == "" {
		_, _ = w.cdpCallLocked("Page.bringToFront", nil, 2*time.Second)
		shotRaw, err := w.cdpCallLocked("Page.captureScreenshot", map[string]any{
			"format":                "png",
			"fromSurface":           true,
			"captureBeyondViewport": false,
			"optimizeForSpeed":      true,
		}, captureTimeout)
		if err != nil {
			w.markCrashedLocked(err)
			return fmt.Errorf("web screenshot capture failed: %w", err)
		}
		var shot struct {
			Data string `json:"data"`
		}
		if err := json.Unmarshal(shotRaw, &shot); err != nil || shot.Data == "" {
			return fmt.Errorf("empty screenshot payload")
		}
		pngB64 = shot.Data
	}
	pngBytes, err := base64.StdEncoding.DecodeString(pngB64)
	if err != nil {
		return fmt.Errorf("decode screenshot base64: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return fmt.Errorf("decode screenshot png: %w", err)
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w.Width, w.Height))
	draw.Draw(rgba, rgba.Bounds(), img, image.Point{}, draw.Src)
	need := w.Width * w.Height * 4
	if len(dst) < need {
		return fmt.Errorf("dst buffer too small: got %d want %d", len(dst), need)
	}
	copy(dst[:need], rgba.Pix[:need])
	return nil
}

// Close shuts down the headless browser process and deletes its temporary profile cleanly.
func (w *WebWorker) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopLocked()
	w.state = ipc.StateStopped
}

func (w *WebWorker) frameTimeout() time.Duration {
	if w.Manifest != nil && w.Manifest.FrameTimeoutMS > 0 {
		return time.Duration(w.Manifest.FrameTimeoutMS) * time.Millisecond
	}
	return 5 * time.Second
}

func (w *WebWorker) markCrashedLocked(err error) {
	w.state = ipc.StateCrashed
	w.lastError = err.Error()
	w.stopLocked()
}

func (w *WebWorker) stopLocked() {
	if w.ws != nil {
		_ = w.ws.Close()
		w.ws = nil
	}
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
		_ = w.cmd.Wait()
		w.cmd = nil
	}
	if w.profileDir != "" {
		_ = os.RemoveAll(w.profileDir)
		w.profileDir = ""
	}
}

func (w *WebWorker) cdpCallLocked(method string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
	if w.ws == nil {
		return nil, fmt.Errorf("websocket closed")
	}
	w.nextID++
	reqID := w.nextID
	payload := map[string]any{
		"id":     reqID,
		"method": method,
	}
	if params != nil {
		payload["params"] = params
	}
	rawReq, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if err := w.ws.WriteText(rawReq); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		msg, err := w.ws.ReadText(deadline)
		if err != nil {
			return nil, err
		}
		var resp struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(msg, &resp); err != nil {
			continue
		}
		if resp.ID != reqID {
			continue // ignore async CDP events
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("CDP %s: %s", method, resp.Error.Message)
		}
		return resp.Result, nil
	}
}

func fetchPageTargetWS(host string) (string, error) {
	client := &http.Client{Timeout: 3 * time.Second}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get("http://" + host + "/json/list")
		if err == nil {
			var targets []struct {
				Type                 string `json:"type"`
				WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&targets)
			_ = resp.Body.Close()
			for _, t := range targets {
				if t.Type == "page" && t.WebSocketDebuggerURL != "" {
					return t.WebSocketDebuggerURL, nil
				}
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	return "", fmt.Errorf("no CDP page target found on %s", host)
}

func flattenParamsForJS(params map[string]param.Value) map[string]any {
	out := make(map[string]any, len(params))
	for k, v := range params {
		switch v.Kind {
		case param.KindFloat:
			out[k] = v.Float
		case param.KindInt:
			out[k] = v.Int
		case param.KindBool:
			out[k] = v.Bool
		case param.KindColor:
			out[k] = v.Color.Hex()
		case param.KindTrigger:
			out[k] = v.Trigger
		default:
			out[k] = v.AsString()
		}
	}
	return out
}

func parseEmittedEvents(raw json.RawMessage) []EmittedEvent {
	var wrap struct {
		Result struct {
			Value []EmittedEvent `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(raw, &wrap) == nil {
		return wrap.Result.Value
	}
	return nil
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (lw *lockedWriter) Write(p []byte) (int, error) {
	lw.mu.Lock()
	defer lw.mu.Unlock()
	return lw.buf.Write(p)
}
