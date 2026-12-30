package engine

import (
	"math"
	"path/filepath"
	"testing"
)

func TestAudioDecodeMixMuteSoloVolumeAndWAVExport(t *testing.T) {
	ClearAudioCache()
	dir := t.TempDir()
	wavPath := filepath.Join(dir, "tone.wav")

	// Generate a 0.5s 440Hz stereo sine wave WAV
	nFrames := AudioSampleRate / 2
	samples := make([]int16, nFrames*2)
	for i := 0; i < nFrames; i++ {
		v := int16(math.Sin(2*math.Pi*440*float64(i)/float64(AudioSampleRate)) * 16000)
		samples[i*2] = v
		samples[i*2+1] = v
	}
	if err := writeWAVFile(wavPath, samples, AudioSampleRate, AudioChannels); err != nil {
		t.Fatalf("writeWAVFile failed: %v", err)
	}

	// 1. Decode WAV & verify waveform peaks
	tr := DecodeAudioTrack(wavPath)
	if tr == nil || !tr.HasAudio || tr.NumFrames() != nFrames {
		t.Fatalf("expected decoded audio track with %d frames, got %+v", nFrames, tr)
	}
	if len(tr.Peaks) < 10 || tr.Peaks[2] < 0.35 {
		t.Fatalf("expected non-zero waveform peaks, got %v", tr.Peaks)
	}

	// 2. Build project with audio layer + Volume param
	proj := NewEmptyProject("AudioTest", "Main", 320, 180, 60, 120, true)
	asset, err := LoadMediaAsset("aud-1", wavPath)
	if err != nil {
		t.Fatalf("LoadMediaAsset failed: %v", err)
	}
	if asset.Kind != MediaAudio || asset.DurationFrames < 25 {
		t.Fatalf("expected MediaAudio with ~30 duration frames, got kind=%s dur=%d", asset.Kind, asset.DurationFrames)
	}
	proj.Media = append(proj.Media, asset)
	proj.Scene.Layers = append(proj.Scene.Layers, Layer{ID: "l-aud", Name: "BGM", Index: 0})
	cl := &Clip{
		ID:         "c-aud",
		Name:       "BGM",
		Kind:       ClipKindMedia,
		AssetID:    "aud-1",
		LayerIndex: 0,
		StartFrame: 0,
		Duration:   30,
		Enabled:    true,
		Params: []ParamSpec{
			{Key: "volume", Label: "Volume", Value: 0.5, Default: 1.0, Min: 0, Max: 2},
		},
	}
	proj.Scene.Clips = append(proj.Scene.Clips, cl)

	// 3. Mix active window -> audible with ~0.24 peak (0.5 volume * 16000/32767)
	out := make([]int16, 1024*2)
	has, pkL, pkR := MixAudioWindow(proj, 0, 1024, out, 1.0, true)
	if !has || pkL < 0.15 || pkL > 0.35 || pkR < 0.15 {
		t.Fatalf("expected audible mixed stereo output around 0.24 peak, got has=%v pkL=%.3f pkR=%.3f", has, pkL, pkR)
	}

	// 4. Mute layer -> silent!
	proj.Scene.Layers[0].Muted = true
	hasMuted, _, _ := MixAudioWindow(proj, 0, 1024, out, 1.0, true)
	if hasMuted {
		t.Fatalf("expected muted layer to produce zero audio")
	}
	proj.Scene.Layers[0].Muted = false

	// 5. Pure audio clip must NOT render visual overlays in Evaluator
	ev := NewEvaluator()
	st := ev.Evaluate(proj, 5, nil)
	if len(st.ActiveClips) != 0 {
		t.Fatalf("expected pure audio clip to be skipped by visual Evaluator, got %d visual clips", len(st.ActiveClips))
	}

	// 6. RenderAudioWAV for offline FFmpeg export muxing
	outWAV := filepath.Join(dir, "mixed.wav")
	wrote, err := RenderAudioWAV(proj, 0, 30, 60, outWAV)
	if err != nil || !wrote {
		t.Fatalf("RenderAudioWAV failed: wrote=%v err=%v", wrote, err)
	}
	reloaded := DecodeAudioTrack(outWAV)
	if reloaded == nil || !reloaded.HasAudio || reloaded.NumFrames() < 20000 {
		t.Fatalf("expected valid rendered WAV track, got %+v", reloaded)
	}
}
