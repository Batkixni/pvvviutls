//go:build !windows

package gpu

import "fmt"

type Device struct{}
type Texture2D struct {
	Width, Height int
	Shared        bool
}
type PixelShader struct{}

func ActiveObjectCount() int64 { return 0 }
func NewDevice() (*Device, error) {
	return nil, fmt.Errorf("D3D11 requires Windows")
}
func (d *Device) DriverName() string      { return "None" }
func (d *Device) FeatureLevelHex() string { return "0x0" }
func (d *Device) CreateTexture2D(w, h int, shared bool) (*Texture2D, error) {
	return nil, fmt.Errorf("D3D11 requires Windows")
}
func (t *Texture2D) Release() {}
func CompileHLSLPixelShader(source, entryPoint string) ([]byte, error) {
	return nil, fmt.Errorf("D3DCompile requires Windows")
}
func (d *Device) CreatePixelShader(source, entryPoint string) (*PixelShader, error) {
	return nil, fmt.Errorf("D3D11 requires Windows")
}
func (ps *PixelShader) Release() {}
func (d *Device) Release()       {}
