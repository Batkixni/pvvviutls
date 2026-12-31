//go:build windows

package gpu

import (
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var (
	d3d11DLL       = syscall.NewLazyDLL("d3d11.dll")
	d3dCompilerDLL = syscall.NewLazyDLL("d3dcompiler_47.dll")

	procD3D11CreateDevice = d3d11DLL.NewProc("D3D11CreateDevice")
	procD3DCompile        = d3dCompilerDLL.NewProc("D3DCompile")

	// activeCOMObjects tracks live D3D11 / DXGI COM references in Debug/Test Leak Detector.
	activeCOMObjects atomic.Int64
)

// ActiveObjectCount returns the current count of unreleased D3D11 COM objects (Leak Detector).
func ActiveObjectCount() int64 {
	return activeCOMObjects.Load()
}

// D3D11 constants (from Windows SDK d3d11.h / dxgiformat.h).
const (
	d3dDriverTypeHardware = 1
	d3dDriverTypeWarp     = 5
	d3d11SDKVersion       = 7

	dxgiFormatR8G8B8A8Unorm = 28

	d3d11UsageDefault         = 0
	d3d11BindShaderResource   = 0x8
	d3d11BindRenderTarget     = 0x20
	d3d11ResourceMiscShared   = 0x2

	// IUnknown::Release is vtable slot 2 on every COM interface.
	vtblRelease = 2

	// ID3D11Device vtable slots (verified against Windows SDK d3d11.h):
	// 0:QueryInterface, 1:AddRef, 2:Release, 3:CreateBuffer, 4:CreateTexture1D,
	// 5:CreateTexture2D, ..., 15:CreatePixelShader
	vtblDeviceCreateTexture2D   = 5
	vtblDeviceCreatePixelShader = 15

	// ID3DBlob vtable slots: 0:QI, 1:AddRef, 2:Release, 3:GetBufferPointer, 4:GetBufferSize
	vtblBlobGetBufferPointer = 3
	vtblBlobGetBufferSize    = 4
)

type comObj struct {
	vtbl *uintptr
}

// nativePtr converts an OS-allocated COM/D3D11 native address into unsafe.Pointer without
// triggering Go's GC-pointer uintptr check (COM memory lives outside Go's managed heap).
func nativePtr(addr uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

func comCall(obj uintptr, slot uintptr, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(nativePtr(obj))
	fn := *(*uintptr)(nativePtr(vtbl + slot*unsafe.Sizeof(uintptr(0))))
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, obj)
	all = append(all, args...)
	r, _, _ := syscall.SyscallN(fn, all...)
	return r
}

func comRelease(ptr *uintptr) {
	if ptr == nil || *ptr == 0 {
		return
	}
	obj := *ptr
	*ptr = 0
	comCall(obj, vtblRelease)
	activeCOMObjects.Add(-1)
}

type d3d11Texture2DDesc struct {
	Width          uint32
	Height         uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleCount    uint32
	SampleQuality  uint32
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

// Device wraps a Zero-CGO Direct3D 11 ID3D11Device + ID3D11DeviceContext with strict COM tracking.
type Device struct {
	mu           sync.Mutex
	device       uintptr
	context      uintptr
	featureLevel uint32
	driver       string
}

// Texture2D wraps a GPU ID3D11Texture2D with deterministic Release() leak tracking.
type Texture2D struct {
	ptr    uintptr
	Width  int
	Height int
	Shared bool
}

// PixelShader wraps a compiled GPU ID3D11PixelShader.
type PixelShader struct {
	ptr uintptr
}

// NewDevice initializes a real Direct3D 11 hardware device (falling back to WARP software GPU
// on headless servers) via pure Go syscall/COM with Zero-CGO.
func NewDevice() (*Device, error) {
	if err := d3d11DLL.Load(); err != nil {
		return nil, fmt.Errorf("d3d11.dll unavailable: %w", err)
	}
	featureLevels := [2]uint32{0xb000, 0xa100} // D3D_FEATURE_LEVEL_11_0, 10_1
	var dev, ctx uintptr
	var chosenLevel uint32

	tryDriver := func(driverType uintptr) uintptr {
		hr, _, _ := procD3D11CreateDevice.Call(
			0, // default adapter
			driverType,
			0,
			0, // flags
			uintptr(unsafe.Pointer(&featureLevels[0])),
			uintptr(len(featureLevels)),
			d3d11SDKVersion,
			uintptr(unsafe.Pointer(&dev)),
			uintptr(unsafe.Pointer(&chosenLevel)),
			uintptr(unsafe.Pointer(&ctx)),
		)
		return hr
	}

	driverName := "Hardware"
	hr := tryDriver(d3dDriverTypeHardware)
	if int32(hr) < 0 {
		driverName = "WARP"
		hr = tryDriver(d3dDriverTypeWarp)
		if int32(hr) < 0 {
			return nil, fmt.Errorf("D3D11CreateDevice failed: HRESULT 0x%08X", uint32(hr))
		}
	}
	activeCOMObjects.Add(2) // device + immediate context
	return &Device{
		device:       dev,
		context:      ctx,
		featureLevel: chosenLevel,
		driver:       driverName,
	}, nil
}

// DriverName returns "Hardware" or "WARP".
func (d *Device) DriverName() string { return d.driver }

// FeatureLevelHex returns e.g. "0xB000" for D3D11_0.
func (d *Device) FeatureLevelHex() string { return fmt.Sprintf("0x%X", d.featureLevel) }

// CreateTexture2D allocates a real GPU ID3D11Texture2D (RGBA8_UNORM), optionally with
// D3D11_RESOURCE_MISC_SHARED for zero-copy DXGI Shared Handle interop with Spout2/WebView2.
func (d *Device) CreateTexture2D(width, height int, shared bool) (*Texture2D, error) {
	if d == nil || d.device == 0 || width <= 0 || height <= 0 {
		return nil, fmt.Errorf("invalid D3D11 device or texture dimensions")
	}
	desc := d3d11Texture2DDesc{
		Width:         uint32(width),
		Height:        uint32(height),
		MipLevels:     1,
		ArraySize:     1,
		Format:        dxgiFormatR8G8B8A8Unorm,
		SampleCount:   1,
		SampleQuality: 0,
		Usage:         d3d11UsageDefault,
		BindFlags:     d3d11BindShaderResource | d3d11BindRenderTarget,
	}
	if shared {
		desc.MiscFlags = d3d11ResourceMiscShared
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.device == 0 {
		return nil, fmt.Errorf("D3D11 device already released")
	}
	var texPtr uintptr
	hr := comCall(d.device, vtblDeviceCreateTexture2D,
		uintptr(unsafe.Pointer(&desc)),
		0, // pInitialData
		uintptr(unsafe.Pointer(&texPtr)),
	)
	if int32(hr) < 0 || texPtr == 0 {
		return nil, fmt.Errorf("CreateTexture2D(%dx%d) failed: HRESULT 0x%08X", width, height, uint32(hr))
	}
	activeCOMObjects.Add(1)
	return &Texture2D{ptr: texPtr, Width: width, Height: height, Shared: shared}, nil
}

// Release releases the GPU ID3D11Texture2D and decrements the Leak Detector counter.
func (t *Texture2D) Release() {
	if t == nil {
		return
	}
	comRelease(&t.ptr)
}

// CompileHLSLPixelShader compiles HLSL source via Windows d3dcompiler_47.dll (`ps_5_0`)
// and returns raw DXBC bytecode or the exact HLSL compiler diagnostic on syntax error.
func CompileHLSLPixelShader(source, entryPoint string) ([]byte, error) {
	if err := d3dCompilerDLL.Load(); err != nil {
		return nil, fmt.Errorf("d3dcompiler_47.dll unavailable: %w", err)
	}
	if entryPoint == "" {
		entryPoint = "PSMain"
	}
	srcBytes := []byte(source)
	if len(srcBytes) == 0 {
		return nil, fmt.Errorf("empty HLSL source")
	}
	entryC := append([]byte(entryPoint), 0)
	targetC := append([]byte("ps_5_0"), 0)

	var codeBlob, errBlob uintptr
	hr, _, _ := procD3DCompile.Call(
		uintptr(unsafe.Pointer(&srcBytes[0])),
		uintptr(len(srcBytes)),
		0, // pSourceName
		0, // pDefines
		0, // pInclude
		uintptr(unsafe.Pointer(&entryC[0])),
		uintptr(unsafe.Pointer(&targetC[0])),
		0, // Flags1
		0, // Flags2
		uintptr(unsafe.Pointer(&codeBlob)),
		uintptr(unsafe.Pointer(&errBlob)),
	)
	if errBlob != 0 {
		activeCOMObjects.Add(1)
		defer comRelease(&errBlob)
	}
	if codeBlob != 0 {
		activeCOMObjects.Add(1)
		defer comRelease(&codeBlob)
	}
	if int32(hr) < 0 || codeBlob == 0 {
		msg := fmt.Sprintf("D3DCompile failed (0x%08X)", uint32(hr))
		if errBlob != 0 {
			ptr := comCall(errBlob, vtblBlobGetBufferPointer)
			sz := comCall(errBlob, vtblBlobGetBufferSize)
			if ptr != 0 && sz > 0 {
				msg = string(unsafe.Slice((*byte)(nativePtr(ptr)), sz))
			}
		}
		return nil, fmt.Errorf("%s", msg)
	}
	ptr := comCall(codeBlob, vtblBlobGetBufferPointer)
	sz := comCall(codeBlob, vtblBlobGetBufferSize)
	out := make([]byte, sz)
	copy(out, unsafe.Slice((*byte)(nativePtr(ptr)), sz))
	return out, nil
}

// CreatePixelShader compiles HLSL and creates a real GPU ID3D11PixelShader on this Device.
func (d *Device) CreatePixelShader(source, entryPoint string) (*PixelShader, error) {
	bytecode, err := CompileHLSLPixelShader(source, entryPoint)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.device == 0 {
		return nil, fmt.Errorf("D3D11 device closed")
	}
	var psPtr uintptr
	hr := comCall(d.device, vtblDeviceCreatePixelShader,
		uintptr(unsafe.Pointer(&bytecode[0])),
		uintptr(len(bytecode)),
		0,
		uintptr(unsafe.Pointer(&psPtr)),
	)
	if int32(hr) < 0 || psPtr == 0 {
		return nil, fmt.Errorf("CreatePixelShader failed: HRESULT 0x%08X", uint32(hr))
	}
	activeCOMObjects.Add(1)
	return &PixelShader{ptr: psPtr}, nil
}

// Release releases the GPU ID3D11PixelShader.
func (ps *PixelShader) Release() {
	if ps == nil {
		return
	}
	comRelease(&ps.ptr)
}

// Release deterministically releases ID3D11DeviceContext and ID3D11Device.
func (d *Device) Release() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	comRelease(&d.context)
	comRelease(&d.device)
}
