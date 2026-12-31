package engine

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
)

// MediaKind classifies an asset inside the Media Bin.
type MediaKind string

const (
	MediaImage MediaKind = "image"
	MediaVideo MediaKind = "video"
	MediaAudio MediaKind = "audio"
)

// MediaAsset represents an imported local image, video, or audio asset stored in the Project panel.
// Image assets are decoded into tightly packed RGBA pixels (pure Go, Zero-CGO) for real-time compositing,
// and video assets are decoded on demand with chunked ffmpeg RGBA caching.
type MediaAsset struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	FolderID       string    `json:"folder_id,omitempty"`
	Kind           MediaKind `json:"kind"`
	Path           string    `json:"path"`
	Width          int       `json:"width"`
	Height         int       `json:"height"`
	FPS            float64   `json:"fps,omitempty"`
	DurationFrames int       `json:"duration_frames,omitempty"`
	PSDSourcePath  string    `json:"psd_source_path,omitempty"` // Original .psd/.psb path for Layer ID hot-reload
	PSDLayerID     int       `json:"psd_layer_id,omitempty"`    // Persistent Photoshop lyid / SeqID
	Pixels         []byte    `json:"-"`                         // RGBA pixels for decoded still images (not written to .pvv JSON)
}

// LoadMediaAsset reads metadata (and decodes RGBA pixels for PNG/JPEG images or probes video streams) from disk.
func LoadMediaAsset(id, path string) (*MediaAsset, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("path is a directory: %s", path)
	}
	ext := strings.ToLower(filepath.Ext(path))
	asset := &MediaAsset{
		ID:   id,
		Name: filepath.Base(path),
		Path: path,
	}
	switch ext {
	case ".png", ".jpg", ".jpeg":
		asset.Kind = MediaImage
		if err := asset.DecodeImage(); err != nil {
			return nil, err
		}
	case ".mp4", ".mov", ".mkv", ".webm", ".avi":
		asset.Kind = MediaVideo
		meta, err := ProbeVideoMeta(path)
		if err == nil {
			asset.Width = meta.Width
			asset.Height = meta.Height
			asset.FPS = meta.FPS
			asset.DurationFrames = meta.DurationFrames
		} else {
			asset.Width, asset.Height = 1280, 720
			asset.FPS = 30
			asset.DurationFrames = 180
		}
		PreloadAudioAsync(path, nil)
	case ".wav", ".mp3", ".flac", ".ogg", ".m4a", ".aac":
		asset.Kind = MediaAudio
		asset.FPS = 60
		if durSec := ProbeAudioDurationSec(path); durSec > 0 {
			asset.DurationFrames = int(durSec*60.0 + 0.5)
		} else {
			asset.DurationFrames = 300
		}
		PreloadAudioAsync(path, nil)
	default:
		asset.Kind = MediaImage
		if err := asset.DecodeImage(); err != nil {
			asset.Kind = MediaVideo
			if meta, perr := ProbeVideoMeta(path); perr == nil {
				asset.Width = meta.Width
				asset.Height = meta.Height
				asset.FPS = meta.FPS
				asset.DurationFrames = meta.DurationFrames
			}
		}
	}
	return asset, nil
}

// DecodeImage decodes a PNG/JPEG file into asset.Pixels (downscaling very large >1920px images to keep RAM light).
func (a *MediaAsset) DecodeImage() error {
	f, err := os.Open(a.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return err
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return fmt.Errorf("empty image")
	}

	// Convert to tightly packed RGBA
	rgba := image.NewRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(rgba, rgba.Bounds(), src, b.Min, draw.Src)

	// Cap decoded preview texture at 1920px on longest edge to keep memory & CPU light.
	maxDim := 1920
	if sw > maxDim || sh > maxDim {
		scale := float64(maxDim) / float64(maxInt(sw, sh))
		nw := maxInt(2, int(float64(sw)*scale))
		nh := maxInt(2, int(float64(sh)*scale))
		dst := make([]byte, nw*nh*4)
		for y := 0; y < nh; y++ {
			sy := (y * sh) / nh
			for x := 0; x < nw; x++ {
				sx := (x * sw) / nw
				si := (sy*sw + sx) * 4
				di := (y*nw + x) * 4
				dst[di] = rgba.Pix[si]
				dst[di+1] = rgba.Pix[si+1]
				dst[di+2] = rgba.Pix[si+2]
				dst[di+3] = rgba.Pix[si+3]
			}
		}
		a.Width, a.Height, a.Pixels = nw, nh, dst
		return nil
	}

	a.Width, a.Height, a.Pixels = sw, sh, rgba.Pix
	return nil
}

// HydrateMedia re-decodes image assets and preloads audio tracks referenced in a loaded .pvv project.
func (p *Project) HydrateMedia() {
	for _, a := range p.Media {
		if a == nil || a.Path == "" {
			continue
		}
		switch a.Kind {
		case MediaImage:
			if len(a.Pixels) == 0 {
				_ = a.DecodeImage()
			}
		case MediaAudio, MediaVideo:
			PreloadAudioAsync(a.Path, nil)
		}
	}
}

// MediaByID returns a MediaAsset by ID (caller holds lock).
func (p *Project) MediaByID(id string) *MediaAsset {
	for _, a := range p.Media {
		if a != nil && a.ID == id {
			return a
		}
	}
	return nil
}
