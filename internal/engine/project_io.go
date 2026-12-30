package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ProjectFileEnvelope wraps a Project for versioned .pvv disk persistence.
type ProjectFileEnvelope struct {
	Format  string   `json:"format"`
	Version int      `json:"version"`
	Project *Project `json:"project"`
}

// CollectReport summarizes a Collect Files project package operation.
type CollectReport struct {
	DestDir       string `json:"dest_dir"`
	ProjectFile   string `json:"project_file"`
	MediaCopied   int    `json:"media_copied"`
	PluginsCopied int    `json:"plugins_copied"`
}

// EnsureComps guarantees Project.Comps contains Project.Scene and ActiveCompID is valid.
func (p *Project) EnsureComps() {
	if p == nil {
		return
	}
	if p.ShutterAngle <= 0 {
		p.ShutterAngle = 180
	}
	if p.ShutterSamples <= 0 {
		p.ShutterSamples = 4
	}
	if p.Scene == nil {
		p.Scene = &Scene{ID: "comp-main", Name: "Main Comp", Graph: &NodeGraph{}}
	}
	if p.Scene.ID == "" {
		p.Scene.ID = "comp-main"
	}
	if p.Scene.Name == "" {
		p.Scene.Name = "Main Comp"
	}
	if p.Scene.Width <= 0 {
		p.Scene.Width = p.Width
	}
	if p.Scene.Height <= 0 {
		p.Scene.Height = p.Height
	}
	if p.Scene.FPS <= 0 {
		p.Scene.FPS = p.FPS
	}
	if p.Scene.DurationFrames <= 0 {
		p.Scene.DurationFrames = p.DurationFrames
	}
	if p.Scene.ShutterAngle <= 0 {
		p.Scene.ShutterAngle = p.ShutterAngle
	}
	if p.Scene.ShutterSamples <= 0 {
		p.Scene.ShutterSamples = p.ShutterSamples
	}
	found := false
	for _, c := range p.Comps {
		if c.ID == p.Scene.ID {
			found = true
			break
		}
	}
	if !found {
		p.Comps = append([]*Scene{p.Scene}, p.Comps...)
	}
	if p.ActiveCompID == "" {
		p.ActiveCompID = p.Scene.ID
	}
}

// CompByID finds a composition by ID (caller holds at least RLock).
func (p *Project) CompByID(id string) *Scene {
	if p == nil {
		return nil
	}
	if p.Scene != nil && p.Scene.ID == id {
		return p.Scene
	}
	for _, c := range p.Comps {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// SetActiveComp switches Project.Scene to the composition with compID (caller holds Lock).
func (p *Project) SetActiveComp(compID string) bool {
	p.EnsureComps()
	target := p.CompByID(compID)
	if target == nil {
		return false
	}
	p.Scene = target
	p.ActiveCompID = target.ID
	if target.Width > 0 && target.Height > 0 {
		p.Width = target.Width
		p.Height = target.Height
	}
	if target.FPS > 0 {
		p.FPS = target.FPS
	}
	if target.DurationFrames > 0 {
		p.DurationFrames = target.DurationFrames
	}
	p.MotionBlurEnabled = target.MotionBlurEnabled
	if target.ShutterAngle > 0 {
		p.ShutterAngle = target.ShutterAngle
	}
	if target.ShutterSamples > 0 {
		p.ShutterSamples = target.ShutterSamples
	}
	p.SlowShutterFPS = target.SlowShutterFPS
	return true
}

// CreateComp creates a new empty Composition inside Project.Comps (caller holds Lock).
func (p *Project) CreateComp(id, name, folderID string, w, h int, fps float64, dur int) *Scene {
	p.EnsureComps()
	if w <= 0 {
		w = p.Width
	}
	if h <= 0 {
		h = p.Height
	}
	if fps <= 0 {
		fps = p.FPS
	}
	if dur <= 0 {
		dur = p.DurationFrames
	}
	sc := &Scene{
		ID:             id,
		Name:           name,
		FolderID:       folderID,
		Width:          w,
		Height:         h,
		FPS:            fps,
		DurationFrames: dur,
		ShutterAngle:   180,
		ShutterSamples: 4,
		Layers:         []Layer{},
		Clips:          []*Clip{},
		Graph: &NodeGraph{
			Nodes: []*Node{
				{
					ID: "node-blend", Title: "Alpha Over", Kind: NodeBlendMode, X: 356, Y: 108, Width: 144, WorkerStatus: WorkerHealthy,
					Inputs:  []NodePort{{ID: "a", Name: "Image", Type: "rgba"}, {ID: "vec", Name: "Vector", Type: "vector"}},
					Outputs: []NodePort{{ID: "out", Name: "Image", Type: "rgba"}},
				},
				{
					ID: "node-out", Title: "Composite Out", Kind: NodeMasterOutput, X: 540, Y: 108, Width: 144, WorkerStatus: WorkerHealthy,
					Inputs: []NodePort{{ID: "in", Name: "Image", Type: "rgba"}},
				},
			},
			Edges: []Edge{
				{ID: "e-out", FromNodeID: "node-blend", FromPortID: "out", ToNodeID: "node-out", ToPortID: "in"},
			},
		},
	}
	p.Comps = append(p.Comps, sc)
	return sc
}

// MarshalProjectJSON serializes a Project safely under RLock into indented JSON bytes (.pvv format).
func MarshalProjectJSON(p *Project) ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("nil project")
	}
	p.Lock()
	p.EnsureComps()
	p.Unlock()

	p.RLock()
	defer p.RUnlock()
	env := ProjectFileEnvelope{
		Format:  "pvvviutls-project",
		Version: 2,
		Project: p,
	}
	return json.MarshalIndent(env, "", "  ")
}

// UnmarshalProjectJSON restores a Project from .pvv (or legacy .avvvi) JSON bytes.
func UnmarshalProjectJSON(raw []byte) (*Project, error) {
	var env ProjectFileEnvelope
	if err := json.Unmarshal(raw, &env); err == nil && env.Project != nil && env.Project.Scene != nil {
		ensureProjectDefaults(env.Project)
		env.Project.HydrateMedia()
		return env.Project, nil
	}
	var proj Project
	if err := json.Unmarshal(raw, &proj); err != nil {
		return nil, err
	}
	if proj.Scene == nil {
		return nil, fmt.Errorf("invalid .pvv project: missing scene")
	}
	ensureProjectDefaults(&proj)
	proj.HydrateMedia()
	return &proj, nil
}

func ensureProjectDefaults(p *Project) {
	if p.Width <= 0 {
		p.Width = 640
	}
	if p.Height <= 0 {
		p.Height = 360
	}
	if p.FPS <= 0 {
		p.FPS = 60
	}
	if p.DurationFrames <= 0 {
		p.DurationFrames = 300
	}
	if p.Scene.Graph == nil {
		p.Scene.Graph = &NodeGraph{}
	}
	p.EnsureComps()
}

// SaveProjectFile atomically writes a Project to disk as a .pvv JSON file (safe for continuous auto-save).
func SaveProjectFile(path string, p *Project) error {
	raw, err := MarshalProjectJSON(p)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return os.WriteFile(path, raw, 0o644)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return os.WriteFile(path, raw, 0o644)
	}
	return nil
}

// LoadProjectFile reads and validates a .pvv project file from disk, resolving relative Footage paths.
func LoadProjectFile(path string) (*Project, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	proj, err := UnmarshalProjectJSON(raw)
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Dir(path)
	for _, m := range proj.Media {
		if m.Path != "" && !filepath.IsAbs(m.Path) {
			resolved := filepath.Join(baseDir, m.Path)
			if _, statErr := os.Stat(resolved); statErr == nil {
				m.Path = resolved
			}
		}
	}
	for _, comp := range proj.Comps {
		for _, cl := range comp.Clips {
			if cl.PluginPath != "" && !filepath.IsAbs(cl.PluginPath) {
				resolved := filepath.Join(baseDir, cl.PluginPath)
				if _, statErr := os.Stat(resolved); statErr == nil {
					cl.PluginPath = filepath.ToSlash(resolved)
				}
			}
		}
	}
	proj.HydrateMedia()
	return proj, nil
}

// CollectProjectFiles packages the project, all referenced media assets, and plugins
// into a portable self-contained folder (like After Effects Collect Files) with relative paths!
func CollectProjectFiles(destDir string, p *Project) (CollectReport, error) {
	var rep CollectReport
	if p == nil || strings.TrimSpace(destDir) == "" {
		return rep, fmt.Errorf("invalid project or destination directory")
	}
	footageDir := filepath.Join(destDir, "Footage")
	pluginsDir := filepath.Join(destDir, "Plugins")
	if err := os.MkdirAll(footageDir, 0o755); err != nil {
		return rep, err
	}
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return rep, err
	}

	// Clone via JSON round-trip so we never mutate live absolute paths in memory!
	raw, err := MarshalProjectJSON(p)
	if err != nil {
		return rep, err
	}
	clone, err := UnmarshalProjectJSON(raw)
	if err != nil {
		return rep, err
	}

	var manifest strings.Builder
	fmt.Fprintf(&manifest, "PVVVIUTLS Collected Project Package\nProject: %s\nResolution: %dx%d @ %.2f fps\n\n", clone.Name, clone.Width, clone.Height, clone.FPS)

	copiedFiles := map[string]string{}
	for _, m := range clone.Media {
		if m.Path == "" {
			continue
		}
		if rel, ok := copiedFiles[m.Path]; ok {
			m.Path = rel
			continue
		}
		dstName := filepath.Base(m.Path)
		dstPath := filepath.Join(footageDir, dstName)
		if err := copyFile(m.Path, dstPath); err == nil {
			rel := filepath.ToSlash(filepath.Join("Footage", dstName))
			copiedFiles[m.Path] = rel
			m.Path = rel
			rep.MediaCopied++
			fmt.Fprintf(&manifest, "[Footage] %s\n", rel)
		}
	}

	for _, comp := range clone.Comps {
		for _, cl := range comp.Clips {
			if cl.PluginPath == "" {
				continue
			}
			if rel, ok := copiedFiles[cl.PluginPath]; ok {
				cl.PluginPath = rel
				continue
			}
			dstName := filepath.Base(cl.PluginPath)
			dstPath := filepath.Join(pluginsDir, dstName)
			if err := copyFile(cl.PluginPath, dstPath); err == nil {
				rel := filepath.ToSlash(filepath.Join("Plugins", dstName))
				copiedFiles[cl.PluginPath] = rel
				cl.PluginPath = rel
				rep.PluginsCopied++
				fmt.Fprintf(&manifest, "[Plugin] %s\n", rel)
			}
		}
	}

	safeName := strings.TrimSpace(clone.Name)
	if safeName == "" {
		safeName = "project"
	}
	safeName = strings.NewReplacer("/", "_", "\\", "_", ":", "_", " ", "_").Replace(safeName)
	pvvPath := filepath.Join(destDir, safeName+".pvv")
	if err := SaveProjectFile(pvvPath, clone); err != nil {
		return rep, err
	}
	_ = os.WriteFile(filepath.Join(destDir, "CollectReport.txt"), []byte(manifest.String()), 0o644)

	rep.DestDir = destDir
	rep.ProjectFile = pvvPath
	return rep, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
