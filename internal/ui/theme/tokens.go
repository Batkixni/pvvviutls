package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Windows 11 Fluent Design System (WinUI 3 / Fluent 2 Dark)
// Follows official Microsoft WinUI 3 Dark resource tokens:
// - Restrained Accent usage (primary CTA, focus bar, active indicator pill only)
// - Subtle Fill for toolbar/command buttons (transparent at rest, soft highlight on hover)
// - Layered translucent Card surfaces over native Windows 11 Mica / Mica Alt / Acrylic
// - Segoe UI Variable Text + Cascadia Mono (tnum)

// Official WinUI 3 Dark Surface & Control Fill Tokens
var (
	// Solid fallback canvas when OS Mica/Acrylic backdrop is unavailable
	ColorCanvas     = s.Hex("#202020") // SolidBackgroundFillColorBase
	ColorCanvasDeep = s.Hex("#141414") // Deep video / viewport surface

	// Layer & Card Surfaces (layered over Mica)
	ColorLayer         = s.RGBA(58, 58, 58, 0.30)      // LayerFillColorDefault
	ColorPanel         = s.RGBA(255, 255, 255, 0.0512) // CardBackgroundFillColorDefault
	ColorPanelElevated = s.RGBA(255, 255, 255, 0.0326) // CardBackgroundFillColorSecondary
	ColorCardSolid     = s.Hex("#2B2B2B")              // Elevated floating card / node base

	// Subtle Fill (WinUI 3 CommandBar & icon buttons: transparent at rest!)
	ColorSubtleRest    = s.Transparent
	ColorSubtleHover   = s.RGBA(255, 255, 255, 0.0605) // SubtleFillColorSecondary
	ColorSubtlePressed = s.RGBA(255, 255, 255, 0.0419) // SubtleFillColorTertiary

	// Standard Control Fill (WinUI 3 Button / NumberBox / ComboBox)
	ColorControl       = s.RGBA(255, 255, 255, 0.0605) // ControlFillColorDefault
	ColorControlHover  = s.RGBA(255, 255, 255, 0.0837) // ControlFillColorSecondary
	ColorControlActive = s.RGBA(255, 255, 255, 0.0326) // ControlFillColorTertiary
	ColorInputActive   = s.RGBA(30, 30, 30, 0.85)      // ControlFillColorInputActive

	// Elevation & Divider Strokes
	ColorBorder       = s.RGBA(255, 255, 255, 0.075)  // ControlStrokeColorDefault
	ColorBorderStrong = s.RGBA(255, 255, 255, 0.13)   // ControlStrokeColorSecondary
	ColorBorderSubtle = s.RGBA(255, 255, 255, 0.055)  // DividerStrokeColorDefault
	ColorInputBottom  = s.RGBA(255, 255, 255, 0.544)  // ControlStrongStrokeColorDefault

	// Windows 11 System Accent (Dark Mode: #60CDFF — strictly restrained!)
	ColorAccent      = s.Hex("#60CDFF")
	ColorAccentHover = s.Hex("#76D5FF")
	ColorAccentPress = s.Hex("#4CC2FF")
	ColorAccentMuted = s.Hex("#60CDFF").Alpha(0.14)
	ColorAccentGlow  = s.Hex("#60CDFF").Alpha(0.28)

	// WinUI 3 Semantic System Colors (Dark)
	ColorDanger      = s.Hex("#FF99A4") // SystemFillColorCritical
	ColorDangerSolid = s.Hex("#C42B1C") // Critical stroke / badge
	ColorDangerMuted = s.Hex("#442726") // SystemFillColorCriticalBackground
	ColorHealthyLED  = s.Hex("#6CCB5F") // SystemFillColorSuccess
	ColorWarnLED     = s.Hex("#FCE100") // SystemFillColorCaution

	// Fluent 2 Typography Hierarchy
	ColorTextPrimary   = s.Hex("#FFFFFF")             // TextFillColorPrimary
	ColorTextSecondary = s.RGBA(255, 255, 255, 0.786) // TextFillColorSecondary
	ColorTextMuted     = s.RGBA(255, 255, 255, 0.544) // TextFillColorTertiary
	ColorTextOnAccent  = s.Hex("#000000")             // TextOnAccentFillColorPrimary

	// Timeline, Patch & Transient Acrylic Surfaces
	ColorClipFill         = s.RGBA(255, 255, 255, 0.075)
	ColorClipFillSelected = s.Hex("#60CDFF").Alpha(0.18)
	ColorRulerTickMajor   = s.RGBA(255, 255, 255, 0.28)
	ColorRulerTickMinor   = s.RGBA(255, 255, 255, 0.11)
	ColorWireIdle         = s.RGBA(255, 255, 255, 0.26)
	ColorGridDot          = s.RGBA(255, 255, 255, 0.085)
	ColorHUDScrim         = s.RGBA(36, 36, 36, 0.86) // Acrylic floating HUD
	ColorDialogSurface    = s.RGBA(44, 44, 44, 0.96) // Fluent Flyout / Command Palette
	ColorNodeCardSurface  = s.Hex("#28282B")         // Blender-inspired matte dark node body

	// Blender-Inspired Node Category Header Colors (muted studio saturation)
	ColorNodeHdrGenerator = s.Hex("#3A4B63") // Input / Generator (Steel Blue)
	ColorNodeHdrTransform = s.Hex("#473C73") // Transform / Vector (Indigo)
	ColorNodeHdrComposite = s.Hex("#2B4F78") // Color / Blend / Composite (Unified Accent Slate)
	ColorNodeHdrShader    = s.Hex("#2A6254") // Shader / Effect (Teal)
	ColorNodeHdrPlugin    = s.Hex("#2B4F78") // External Plugin Worker (Cobalt)
	ColorNodeHdrOutput    = s.Hex("#364152") // Master Output (Dark Slate)

	// Unified Studio Accent Socket Colors (no yellow anywhere)
	ColorSocketRGBA   = s.Hex("#60CDFF") // Image / Mask / Primary Accent (Unified Ice Blue)
	ColorSocketFloat  = s.Hex("#A1A1A6") // Signal / Scalar Float (Silver-Gray)
	ColorSocketVector = s.Hex("#8B9CF4") // Vector / Coord (Soft Periwinkle)

	// After Effects-Inspired Muted Layer Label Colors
	AELabelColors = []s.Color{
		s.Hex("#5C6F8C"), // Slate Blue (Backdrop)
		s.Hex("#3C8AC9"), // AE Cerulean (Orbital Ring)
		s.Hex("#7A68B8"), // AE Lavender (Grid Frame)
		s.Hex("#3B9E85"), // AE Seafoam (Audio Spectrum)
		s.Hex("#C77B3B"), // AE Peach/Amber (Post & Plugins)
		s.Hex("#B85874"), // AE Rose (Extra layers)
	}
)

// 4px Base Grid Spacing Tokens
const (
	Space0  float32 = 0
	Space05 float32 = 2
	Space1  float32 = 4
	Space2  float32 = 8
	Space3  float32 = 12
	Space4  float32 = 16
	Space5  float32 = 20
	Space6  float32 = 24
	Space8  float32 = 32
)

// WinUI 3 Corner Radii Tokens
const (
	RadiusNone float32 = 0
	RadiusXS   float32 = 4 // WinUI 3 ControlCornerRadius
	RadiusSM   float32 = 6
	RadiusMD   float32 = 8 // WinUI 3 Overlay / Card / Window CornerRadius
	RadiusPill float32 = 999
)

// Border Width Tokens
const (
	BorderHairline float32 = 1
	BorderFocus    float32 = 1.5
	BorderDanger   float32 = 1.5
)

// Windows 11 Fluent 2 Type Ramp
const (
	FontSans           = "Segoe UI Variable Text, Segoe UI, -apple-system, sans-serif"
	FontMono           = "Cascadia Mono, JetBrains Mono, Consolas, monospace"
	FontFeatureTabular = "tnum"

	TextCaption float32 = 11.5
	TextXS      float32 = 11
	TextSM      float32 = 12
	TextBase    float32 = 13
	TextMD      float32 = 14
	TextSubtitle float32 = 15

	WeightRegular = s.Regular
	WeightMedium  = s.Medium
	WeightSemi    = s.Semibold
	WeightBold    = s.Bold
)

// Structural Geometry Tokens (WinUI 3 proportions)
const (
	HeaderHeight       float32 = 36 // Native Win11 titlebar height
	ToolbarHeight      float32 = 40 // WinUI 3 CommandBar height
	ControlHeight      float32 = 28 // Compact Fluent control height
	IconBtnSize        float32 = 28 // Standard WinUI 3 icon button
	PillHeight         float32 = 24
	RulerHeight        float32 = 28
	TrackHeight        float32 = 36
	TrackHeaderWidth   float32 = 172
	InspectorColWidth  float32 = 320
	NodeHeaderHeight   float32 = 30
	PlayheadWidth      float32 = 1.5
	CommandPaletteW    float32 = 460
	CommandPaletteMaxH float32 = 340
)

// Reusable Style Bundles
var (
	StyleMonoTabular = s.Of(
		s.Font(FontMono),
		s.FontFeatures(FontFeatureTabular),
	)
	StyleFill = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
	)
	StylePaletteShadow = s.BoxShadow{
		X:     0,
		Y:     16,
		Blur:  36,
		Color: s.RGBA(0, 0, 0, 0.52),
	}
	StyleCardShadow = s.BoxShadow{
		X:     0,
		Y:     4,
		Blur:  12,
		Color: s.RGBA(0, 0, 0, 0.28),
	}
	StyleDangerGlow = s.BoxShadow{
		X:     0,
		Y:     4,
		Blur:  16,
		Color: s.RGBA(196, 43, 28, 0.35),
	}
)

// ApplyFluentBackdrop configures the current window's root to reveal Windows 11's
// native Mica / Mica Alt / Acrylic backdrop wherever the view leaves it transparent.
func ApplyFluentBackdrop() ui.Reader[bool] {
	c := ui.Current()
	vibrant := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Background(ColorCanvas)
	}))
	return vibrant
}

// StyleWindowContainer returns the top-level Fluent window container style.
func StyleWindowContainer(vibrant ui.Reader[bool]) s.Attr {
	return s.Dynamic(func() s.Attr {
		bg := ColorCanvas
		if vibrant.Get() {
			bg = s.Transparent
		}
		return s.Of(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Background(bg),
			s.Overflow(s.Clip),
		)
	})
}

// BuildMyGoTheme produces a custom MyGo *ui.Theme tuned to Windows 11 Fluent 2 Dark.
func BuildMyGoTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = ColorCanvas
	t.Surface = ColorControl
	t.SurfaceHover = ColorControlHover
	t.SurfacePressed = ColorControlActive
	t.Text = ColorTextPrimary
	t.TextMuted = ColorTextSecondary
	t.Border = ColorBorder
	t.BorderStrong = ColorBorderStrong
	t.Accent = ColorAccent
	t.AccentHover = ColorAccentHover
	t.AccentText = ColorTextOnAccent
	t.Danger = ColorDangerSolid
	t.Success = ColorHealthyLED
	t.Warning = ColorWarnLED
	t.Radius = RadiusXS
	t.Font = FontSans
	t.FontSize = TextBase
	t.Spacing = Space1
	return t
}

// BuildMyGoLightTheme produces a Windows 11 Fluent 2 Light theme.
func BuildMyGoLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#F3F3F3")
	t.Surface = s.RGBA(255, 255, 255, 0.72)
	t.SurfaceHover = s.RGBA(249, 249, 249, 0.50)
	t.SurfacePressed = s.RGBA(249, 249, 249, 0.30)
	t.Text = s.Hex("#1A1A1A")
	t.TextMuted = s.Hex("#5C5C5C")
	t.Border = s.RGBA(0, 0, 0, 0.08)
	t.BorderStrong = s.RGBA(0, 0, 0, 0.16)
	t.Accent = s.Hex("#0067C0")
	t.AccentHover = s.Hex("#1975C5")
	t.AccentText = s.Hex("#FFFFFF")
	t.Danger = s.Hex("#C42B1C")
	t.Success = s.Hex("#0F7B0F")
	t.Warning = s.Hex("#9D5D00")
	t.Radius = RadiusXS
	t.Font = FontSans
	t.FontSize = TextBase
	t.Spacing = Space1
	return t
}
