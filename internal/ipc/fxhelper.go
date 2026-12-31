package ipc

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"avvvi/internal/procjob"
)

// ProtocolVersion matches Batkixni/fx-helpers protocol: 1.
const ProtocolVersion = 1

// HelperKind identifies which fx-helpers binary hosts the plugin.
type HelperKind string

const (
	HelperAEX     HelperKind = "aex-helper"
	HelperOFX     HelperKind = "ofx-helper"
	HelperEC      HelperKind = "ec-helper"
	HelperLua     HelperKind = "lua-helper"
)

// DetectHelperKind determines whether a plugin path belongs to ofx-helper (.ofx / .ofx.bundle),
// ec-helper (EffectCraft Rust effects), or aex-helper (.aex / .plugin).
func DetectHelperKind(helperHint, pluginPath string) HelperKind {
	if helperHint == string(HelperEC) {
		return HelperEC
	}
	if helperHint == string(HelperOFX) {
		return HelperOFX
	}
	lower := strings.ToLower(strings.TrimSpace(pluginPath))
	if strings.HasPrefix(lower, "ec:") || strings.HasPrefix(lower, "effectcraft:") {
		return HelperEC
	}
	if strings.Contains(lower, ".ofx") {
		return HelperOFX
	}
	return HelperAEX
}

// ParamSet mirrors Batkixni/fx-helpers Render request parameter payload.
type ParamSet struct {
	ID    string  `json:"id,omitempty"`
	Index int     `json:"index,omitempty"`
	Aex   string  `json:"aex,omitempty"`
	Value float64 `json:"value"`
	X     float64 `json:"x,omitempty"`
	Y     float64 `json:"y,omitempty"`
	Z     float64 `json:"z,omitempty"`
	R     float64 `json:"r,omitempty"`
	G     float64 `json:"g,omitempty"`
	B     float64 `json:"b,omitempty"`
	A     float64 `json:"a,omitempty"`
	Text  string  `json:"text,omitempty"`
}

// ParamDescriptor describes a normalized parameter returned by fx-helpers `load`/`scan`.
type ParamDescriptor struct {
	ID       string   `json:"id,omitempty"`
	Index    int      `json:"index,omitempty"`
	Aex      string   `json:"aex,omitempty"`
	Group    string   `json:"group,omitempty"`
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Default  any      `json:"default,omitempty"`
	Min      float64  `json:"min,omitempty"`
	Max      float64  `json:"max,omitempty"`
	Decimals int      `json:"decimals,omitempty"`
	Integer  bool     `json:"integer,omitempty"`
	Options  []string `json:"options,omitempty"`
}

// DefaultFloat normalizes the JSON default value (float64, int, or bool) into a float64.
func (d ParamDescriptor) DefaultFloat() float64 {
	switch v := d.Default.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case bool:
		if v {
			return 1
		}
		return 0
	default:
		return d.Min
	}
}

// EffectManifest describes a plugin effect discovered by `load` or `scan`.
type EffectManifest struct {
	ID        string            `json:"id,omitempty"`
	Name      string            `json:"name"`
	Category  string            `json:"category,omitempty"`
	HasDialog bool              `json:"has_dialog,omitempty"`
	Path      string            `json:"path,omitempty"`
	Params    []ParamDescriptor `json:"params,omitempty"`
}

type fxRequest struct {
	Op       string     `json:"op"`
	Path     string     `json:"path,omitempty"`
	ID       string     `json:"id,omitempty"`
	Instance uint64     `json:"instance,omitempty"`
	Width    int        `json:"width,omitempty"`
	Height   int        `json:"height,omitempty"`
	Time     float64    `json:"time,omitempty"`
	FPS      float64    `json:"fps,omitempty"`
	Params   []ParamSet `json:"params,omitempty"`
	Pixels   string     `json:"pixels,omitempty"`
	Index    int        `json:"index,omitempty"`
}

type fxResponse struct {
	OK       bool             `json:"ok"`
	Protocol int              `json:"protocol,omitempty"`
	Name     string           `json:"name,omitempty"`
	Error    string           `json:"error,omitempty"`
	Width    int              `json:"width,omitempty"`
	Height   int              `json:"height,omitempty"`
	Pixels   string           `json:"pixels,omitempty"`
	Effects  []EffectManifest `json:"effects,omitempty"`
}

// WorkerState describes the live supervision status of an out-of-process worker.
type WorkerState int

const (
	StateStopped WorkerState = iota
	StateRunning
	StateCrashed
	StateMockHealthy // fallback when fx-helpers binary is not installed yet
)

func (s WorkerState) String() string {
	switch s {
	case StateRunning:
		return "RUNNING"
	case StateCrashed:
		return "CRASHED"
	case StateMockHealthy:
		return "SIMULATED"
	default:
		return "STOPPED"
	}
}

// FXWorker supervises a single Batkixni/fx-helpers child process (aex-helper or ofx-helper).
// All third-party native .aex/.ofx execution happens out-of-process for strict Crash Isolation.
type FXWorker struct {
	mu sync.Mutex

	NodeID     string
	Kind       HelperKind
	BinaryPath string
	PluginPath string
	EffectID   string

	loadedPath string
	state      WorkerState
	lastError string
	restarts  int
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stdout    *bufio.Scanner
	stderrBuf strings.Builder
}

// NewFXWorker creates a supervised worker targeting aex-helper or ofx-helper.
func NewFXWorker(nodeID string, kind HelperKind, binaryPath string) *FXWorker {
	if binaryPath == "" {
		binaryPath = ResolveHelperBinary(kind)
	}
	return &FXWorker{
		NodeID:     nodeID,
		Kind:       kind,
		BinaryPath: binaryPath,
		state:      StateStopped,
	}
}

// ResolveHelperBinary looks for aex-helper.exe / ofx-helper.exe in ./bin, PATH, or exe dir.
func ResolveHelperBinary(kind HelperKind) string {
	exeName := string(kind)
	if os.PathSeparator == '\\' && !strings.HasSuffix(exeName, ".exe") {
		exeName += ".exe"
	}
	candidates := []string{
		filepath.Join("bin", exeName),
		filepath.Join("..", "..", "..", "bin", exeName),
		filepath.Join("tools", "fx-helpers", exeName),
		exeName,
	}
	if self, err := os.Executable(); err == nil {
		base := filepath.Dir(self)
		candidates = append([]string{
			filepath.Join(base, "bin", exeName),
			filepath.Join(base, exeName),
		}, candidates...)
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	if found, err := exec.LookPath(exeName); err == nil {
		return found
	}
	return ""
}

// State returns the current worker status, last error, and restart count.
func (w *FXWorker) State() (WorkerState, string, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.state, w.lastError, w.restarts
}

// PID returns the OS process ID of the running child worker, or 0 if not running.
func (w *FXWorker) PID() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cmd != nil && w.cmd.Process != nil {
		return w.cmd.Process.Pid
	}
	return 0
}

// Start launches the fx-helpers child process and verifies protocol: 1 via ping.
// If the binary is not present on disk, it enters StateMockHealthy cleanly without crashing.
func (w *FXWorker) Start(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.stopLocked()
	w.lastError = ""

	if w.BinaryPath == "" {
		w.BinaryPath = ResolveHelperBinary(w.Kind)
	}
	if w.BinaryPath == "" {
		w.state = StateMockHealthy
		w.lastError = fmt.Sprintf("%s binary not found (place in ./bin or PATH for live .aex/.ofx)", w.Kind)
		return nil
	}

	cmd := exec.CommandContext(ctx, w.BinaryPath)
	hideCmdWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		w.state = StateCrashed
		w.lastError = err.Error()
		return err
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		w.state = StateCrashed
		w.lastError = err.Error()
		return err
	}
	w.stderrBuf.Reset()
	cmd.Stderr = &w.stderrBuf

	if err := cmd.Start(); err != nil {
		w.state = StateCrashed
		w.lastError = err.Error()
		return err
	}
	_ = procjob.AssignProcess(cmd)

	scanner := bufio.NewScanner(stdoutPipe)
	// Allow up to 64 MiB base64 JSON lines for high-res RGBA frames.
	scanner.Buffer(make([]byte, 256*1024), 96*1024*1024)

	w.cmd = cmd
	w.stdin = stdin
	w.stdout = scanner

	resp, err := w.roundTripLocked(fxRequest{Op: "ping"})
	if err != nil {
		w.state = StateCrashed
		w.lastError = fmt.Sprintf("ping failed: %v", err)
		w.stopLocked()
		return err
	}
	if !resp.OK || resp.Protocol != ProtocolVersion {
		w.state = StateCrashed
		w.lastError = fmt.Sprintf("protocol mismatch: got %d (%s)", resp.Protocol, resp.Error)
		w.stopLocked()
		return errors.New(w.lastError)
	}

	w.state = StateRunning
	w.loadedPath = ""
	return nil
}

// Reload restarts a crashed or stopped worker cleanly.
func (w *FXWorker) Reload(ctx context.Context) error {
	w.mu.Lock()
	w.restarts++
	w.mu.Unlock()
	return w.Start(ctx)
}

// SimulateCrash forces the worker into StateCrashed to test non-blocking crash isolation UI.
func (w *FXWorker) SimulateCrash(reason string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopLocked()
	w.state = StateCrashed
	if reason == "" {
		reason = "SIGSEGV in native plugin (0xC0000005) — isolated from host"
	}
	w.lastError = reason
}

// Scan queries ofx-helper for all installed OpenFX 1.4 bundles on the system.
func (w *FXWorker) Scan() ([]EffectManifest, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state != StateRunning {
		return nil, fmt.Errorf("worker %s not running (%s)", w.Kind, w.state)
	}
	resp, err := w.roundTripLocked(fxRequest{Op: "scan"})
	if err != nil {
		w.markCrashedLocked(err)
		return nil, err
	}
	if !resp.OK {
		return nil, errors.New(resp.Error)
	}
	return resp.Effects, nil
}

// Load inspects an .aex file or .ofx bundle and returns its normalized effect manifests.
func (w *FXWorker) Load(pluginPath string) ([]EffectManifest, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.PluginPath = pluginPath
	if w.state != StateRunning {
		return nil, fmt.Errorf("worker %s not running (%s)", w.Kind, w.state)
	}
	resp, err := w.roundTripLocked(fxRequest{Op: "load", Path: pluginPath})
	if err != nil {
		w.markCrashedLocked(err)
		return nil, err
	}
	if !resp.OK {
		return nil, errors.New(resp.Error)
	}
	w.loadedPath = pluginPath
	return resp.Effects, nil
}

// RenderFrame sends an RGBA8 frame to the out-of-process fx-helpers worker and writes
// the processed RGBA8 pixels back into dst (which may alias src).
func (w *FXWorker) RenderFrame(width, height int, timeSec, fps float64, params []ParamSet, src, dst []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state != StateRunning {
		return fmt.Errorf("worker %s unavailable (%s)", w.Kind, w.state)
	}
	// Ensure plugin/bundle is loaded inside this worker process before first render (required by ofx-helper!).
	if w.Kind != HelperEC && w.PluginPath != "" && w.loadedPath != w.PluginPath {
		lresp, lerr := w.roundTripLocked(fxRequest{Op: "load", Path: w.PluginPath})
		if lerr != nil {
			w.markCrashedLocked(lerr)
			return lerr
		}
		if !lresp.OK {
			return errors.New(lresp.Error)
		}
		w.loadedPath = w.PluginPath
	}
	req := fxRequest{
		Op:       "render",
		Path:     w.PluginPath,
		ID:       w.EffectID,
		Instance: 1,
		Width:    width,
		Height:   height,
		Time:     timeSec,
		FPS:      fps,
		Params:   params,
		Pixels:   base64.StdEncoding.EncodeToString(src),
	}
	resp, err := w.roundTripLocked(req)
	if err != nil {
		w.markCrashedLocked(err)
		return err
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	decoded, err := base64.StdEncoding.DecodeString(resp.Pixels)
	if err != nil {
		return fmt.Errorf("decode pixels: %w", err)
	}
	if len(decoded) != len(dst) {
		return fmt.Errorf("pixel byte mismatch: got %d want %d", len(decoded), len(dst))
	}
	copy(dst, decoded)
	return nil
}

// Button invokes a plugin button parameter (PF_Cmd_USER_CHANGED_PARAM) on aex-helper.
func (w *FXWorker) Button(index int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state != StateRunning {
		return fmt.Errorf("worker %s unavailable (%s)", w.Kind, w.state)
	}
	resp, err := w.roundTripLocked(fxRequest{
		Op:       "button",
		Path:     w.PluginPath,
		Instance: 1,
		Index:    index,
	})
	if err != nil {
		w.markCrashedLocked(err)
		return err
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	return nil
}

// Dialog opens a plugin's native Options / License dialog (PF_Cmd_DO_DIALOG) on aex-helper.
func (w *FXWorker) Dialog() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state != StateRunning {
		return fmt.Errorf("worker %s unavailable (%s)", w.Kind, w.state)
	}
	resp, err := w.roundTripLocked(fxRequest{
		Op:       "dialog",
		Path:     w.PluginPath,
		Instance: 1,
	})
	if err != nil {
		w.markCrashedLocked(err)
		return err
	}
	if !resp.OK {
		return errors.New(resp.Error)
	}
	return nil
}

// Close gracefully sends `quit` and terminates the worker child process.
func (w *FXWorker) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.state == StateRunning && w.stdin != nil {
		_, _ = w.roundTripLocked(fxRequest{Op: "quit"})
	}
	w.stopLocked()
	w.state = StateStopped
}

func (w *FXWorker) roundTripLocked(req fxRequest) (fxResponse, error) {
	var resp fxResponse
	if w.stdin == nil || w.stdout == nil {
		return resp, errors.New("worker pipes closed")
	}
	line, err := json.Marshal(req)
	if err != nil {
		return resp, err
	}
	line = append(line, '\n')
	if _, err := w.stdin.Write(line); err != nil {
		return resp, fmt.Errorf("write stdin: %w", err)
	}
	if !w.stdout.Scan() {
		if err := w.stdout.Err(); err != nil {
			return resp, fmt.Errorf("read stdout: %w", err)
		}
		return resp, io.EOF
	}
	if err := json.Unmarshal(w.stdout.Bytes(), &resp); err != nil {
		return resp, fmt.Errorf("parse response: %w", err)
	}
	return resp, nil
}

func (w *FXWorker) markCrashedLocked(err error) {
	w.state = StateCrashed
	w.lastError = err.Error()
	w.stopLocked()
}

func (w *FXWorker) stopLocked() {
	if w.stdin != nil {
		_ = w.stdin.Close()
		w.stdin = nil
	}
	if w.cmd != nil && w.cmd.Process != nil {
		done := make(chan struct{})
		go func(c *exec.Cmd) {
			_ = c.Wait()
			close(done)
		}(w.cmd)
		select {
		case <-done:
		case <-time.After(300 * time.Millisecond):
			_ = w.cmd.Process.Kill()
		}
		w.cmd = nil
	}
	w.stdout = nil
}

// Supervisor manages all out-of-process plugin workers indexed by DAG NodeID.
type Supervisor struct {
	mu      sync.RWMutex
	workers map[string]*FXWorker
}

// NewSupervisor initializes an empty worker supervisor.
func NewSupervisor() *Supervisor {
	return &Supervisor{
		workers: make(map[string]*FXWorker),
	}
}

// Register adds and starts a worker for a DAG plugin node.
func (s *Supervisor) Register(ctx context.Context, nodeID string, kind HelperKind) *FXWorker {
	w := NewFXWorker(nodeID, kind, "")
	_ = w.Start(ctx)
	s.mu.Lock()
	s.workers[nodeID] = w
	s.mu.Unlock()
	return w
}

// EnsurePluginWorker returns an already-running worker for nodeID+kind or starts one,
// binding its PluginPath and EffectID so subsequent RenderFrame calls execute out-of-process.
func (s *Supervisor) EnsurePluginWorker(ctx context.Context, nodeID string, kind HelperKind, pluginPath, effectID string) *FXWorker {
	s.mu.RLock()
	w := s.workers[nodeID]
	s.mu.RUnlock()

	if w != nil && w.Kind == kind {
		st, _, _ := w.State()
		if st == StateRunning {
			w.mu.Lock()
			w.PluginPath = pluginPath
			w.EffectID = effectID
			w.mu.Unlock()
			return w
		}
		w.Close()
	}
	w = NewFXWorker(nodeID, kind, "")
	w.PluginPath = pluginPath
	w.EffectID = effectID
	_ = w.Start(ctx)
	s.mu.Lock()
	s.workers[nodeID] = w
	s.mu.Unlock()
	return w
}

// Worker looks up a worker by DAG node ID.
func (s *Supervisor) Worker(nodeID string) *FXWorker {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.workers[nodeID]
}

// ShutdownAll cleanly shuts down all supervised child processes.
func (s *Supervisor) ShutdownAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.workers {
		w.Close()
	}
}
