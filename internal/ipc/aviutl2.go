package ipc

// HelperAviUtl2 identifies the out-of-process AviUtl2 SDK host worker
// (supports native .auf2 filter, .aui2 input, and .auo2 output plugins
// with strict Zero-CGO host isolation and Shared Memory frame exchange).
const HelperAviUtl2 HelperKind = "aviutl2-helper"

// AviUtl2PluginKind classifies an AviUtl2 SDK native plugin binary.
type AviUtl2PluginKind string

const (
	AviUtl2Filter AviUtl2PluginKind = "auf2"
	AviUtl2Input  AviUtl2PluginKind = "aui2"
	AviUtl2Output AviUtl2PluginKind = "auo2"
)

// AviUtl2HostSpec describes the out-of-process worker contract for aviutl2_sdk
// plugins reusing the same JSON-lines control + FrameRingBuffer pixel transport.
type AviUtl2HostSpec struct {
	PluginKind AviUtl2PluginKind `json:"plugin_kind"`
	PluginPath string            `json:"plugin_path"`
	ShmName    string            `json:"shm_name,omitempty"`
}
