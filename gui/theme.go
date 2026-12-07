package gui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The design tokens of the 工作台 console (direction C) and the three macOS
// layouts, as src/styles/theme.css and mac.css had them: graphite surfaces,
// one accent, system type. Every view takes its colors from Palette and its
// sizes from the constants below, never literals (design/UI-PASS-RULES.md).

// Type scale. UI text uses the five sizes only; headings the three after.
const (
	FsXs = 11
	FsSm = 12
	Fs   = 13
	FsMd = 14
	FsLg = 15
	FsH3 = 18
	FsH2 = 22
	FsH1 = 28
)

// Radii and fixed metrics.
const (
	RadiusSm = 3
	Radius   = 5
	RadiusLg = 8

	RailW   = 44
	ListW   = 292 // the list column's default width, dragged at its edge
	SideW   = 232 // the macOS layouts' source list, dragged too
	TabsH   = 34
	StatusH = 24
	RowH    = 30

	// Control heights: small, default and form fields in dialogs/settings.
	CtlSm = 24
	Ctl   = 28
	CtlLg = 32

	GlassGap    = 6
	GlassRadius = 12
)

// Layout is the window's composition: the console, or one of three macOS
// styles around the same source list.
type Layout string

const (
	LayoutConsole Layout = "console" // 工作台
	LayoutMac     Layout = "mac"     // 备忘录
	LayoutMail    Layout = "mail"    // 邮件
	LayoutGlass   Layout = "glass"   // 液态玻璃
)

// Layouts in the order Settings lists them.
var Layouts = []Layout{LayoutConsole, LayoutMac, LayoutMail, LayoutGlass}

// LayoutLabel is a layout's name in Settings.
func LayoutLabel(l Layout) string {
	switch l {
	case LayoutMac:
		return "备忘录"
	case LayoutMail:
		return "邮件"
	case LayoutGlass:
		return "液态玻璃"
	}
	return "工作台"
}

// Mac reports whether the layout puts the source list under the traffic lights.
func (l Layout) Mac() bool { return l != LayoutConsole }

// Titlebar is the height of the layout's top toolbars, where the traffic
// lights sit (layout.go makes the window for it).
func (l Layout) Titlebar() float32 {
	if l == LayoutGlass || l == LayoutMac {
		// 备忘录 has the unified toolbar of Notes and Finder.
		return 52
	}
	return 36
}

// Palette is the resolved color tokens for one appearance, accent and layout.
type Palette struct {
	Dark bool

	BgRail, BgSidebar, BgList, BgMain ui.Color
	Surface, Surface2                 ui.Color
	Border, BorderStrong              ui.Color
	Text, Text2, Text3, Text4         ui.Color

	Accent, AccentHover, AccentSoft, AccentLine, AccentText ui.Color

	// Hover, Active and Selected are translucent tints, so a selection reads
	// the same over any surface and can glide across rows.
	Hover, Active, Selected ui.Color
	// GlassSel is the selection over glass (液态玻璃's sidebar rows and tabs).
	GlassSel ui.Color

	Green, Red, Amber, Blue ui.Color
	CodeBg, Mark, KbdBg     ui.Color

	// Shadow is for small popovers, ShadowLg for dialogs and the palette.
	Shadow, ShadowLg Shadow
}

// Shadow is one box shadow.
type Shadow struct {
	X, Y, Blur, Spread float32
	Color              ui.Color
}

// Apply casts the shadow on e.
func (s Shadow) Apply(e ui.Element) ui.Element { return e.Shadow(s.X, s.Y, s.Blur, s.Spread, s.Color) }

func mix(a, b ui.Color, aShare float32) ui.Color {
	// color-mix(in srgb, a share, b): Mix takes b's share.
	return a.Mix(b, 1-aShare)
}

// NewPalette resolves the tokens.
func NewPalette(dark bool, accent Accent, layout Layout) *Palette {
	shades := AccentShades(accent)
	var p Palette
	p.Dark = dark
	if !dark {
		p.BgRail = ui.Hex("#eef0f2")
		p.BgSidebar = ui.Hex("#f6f7f8")
		p.BgList = ui.Hex("#f6f7f8")
		p.BgMain = ui.Hex("#ffffff")
		p.Surface = ui.Hex("#ffffff")
		p.Surface2 = ui.Hex("#f2f3f5")
		p.Border = ui.Hex("#e5e7ea")
		p.BorderStrong = ui.Hex("#d1d4d9")
		p.Text = ui.Hex("#17181a")
		p.Text2 = ui.Hex("#4a4e55")
		p.Text3 = ui.Hex("#868b93")
		p.Text4 = ui.Hex("#b2b6bc")
		p.Accent = ui.Hex(shades.Light)
		p.AccentHover = mix(p.Accent, ui.Hex("#000000"), 0.86)
		p.AccentSoft = p.Accent.Alpha(0.10)
		p.AccentLine = p.Accent.Alpha(0.45)
		// Every preset's light shade is deep enough for white text.
		p.AccentText = ui.Hex(TextOn(shades.Light))
		if isPreset(accent) {
			p.AccentText = ui.Hex("#ffffff")
		}
		p.Hover = ui.RGBA(20, 22, 26, 0.04)
		p.Active = ui.RGBA(20, 22, 26, 0.075)
		p.Selected = p.Accent.Alpha(0.11)
		p.Green = ui.Hex("#2f8a52")
		p.Red = ui.Hex("#c9443a")
		p.Amber = ui.Hex("#b7791f")
		p.Blue = ui.Hex("#3c6db0")
		p.Shadow = Shadow{0, 2, 8, 0, ui.RGBA(20, 22, 26, 0.12)}
		p.ShadowLg = Shadow{0, 8, 28, 0, ui.RGBA(20, 22, 26, 0.16)}
		p.CodeBg = ui.Hex("#f4f5f7")
		p.Mark = p.Accent.Alpha(0.22)
		p.KbdBg = ui.Hex("#eef0f2")
	} else {
		p.BgRail = ui.Hex("#0f1012")
		p.BgSidebar = ui.Hex("#17181b")
		p.BgList = ui.Hex("#17181b")
		p.BgMain = ui.Hex("#121315")
		p.Surface = ui.Hex("#1c1d21")
		p.Surface2 = ui.Hex("#222328")
		p.Border = ui.Hex("#25272b")
		p.BorderStrong = ui.Hex("#34363c")
		p.Text = ui.Hex("#e7e6e2")
		p.Text2 = ui.Hex("#abacaf")
		p.Text3 = ui.Hex("#74767c")
		p.Text4 = ui.Hex("#50525a")
		p.Accent = ui.Hex(shades.Dark)
		p.AccentHover = mix(p.Accent, ui.Hex("#ffffff"), 0.82)
		p.AccentSoft = p.Accent.Alpha(0.13)
		p.AccentLine = p.Accent.Alpha(0.45)
		p.AccentText = ui.Hex(TextOn(shades.Dark))
		p.Hover = ui.RGBA(255, 255, 255, 0.045)
		p.Active = ui.RGBA(255, 255, 255, 0.08)
		p.Selected = p.Accent.Alpha(0.06)
		p.Green = ui.Hex("#74c290")
		p.Red = ui.Hex("#e8695d")
		p.Amber = ui.Hex("#e5a03a")
		p.Blue = ui.Hex("#86a8d6")
		p.Shadow = Shadow{0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.45)}
		p.ShadowLg = Shadow{0, 10, 32, 0, ui.RGBA(0, 0, 0, 0.55)}
		p.CodeBg = ui.Hex("#0e0f11")
		p.Mark = p.Accent.Alpha(0.28)
		p.KbdBg = ui.Hex("#222328")
	}
	p.GlassSel = p.Accent.Alpha(0.12)
	if layout == LayoutGlass {
		// Selections take a light accent tint, as the system's do in this style.
		p.Selected = p.GlassSel
	}
	return &p
}

// Theme turns the palette into the theme MyGo's widgets draw with, so
// inputs, menus, selects and scroll bars match the app's own elements.
func (p *Palette) Theme(base *ui.Theme) *ui.Theme {
	t := *base.WithAccent(p.Accent)
	t.Dark = p.Dark
	t.Background = p.BgMain
	t.Surface = p.Surface
	t.SurfaceHover = mix(p.Surface, p.Text, 0.96)
	t.SurfacePressed = mix(p.Surface, p.Text, 0.92)
	t.Border = p.BorderStrong
	t.Text = p.Text
	t.TextMuted = p.Text3
	t.Accent = p.Accent
	t.AccentHover = p.AccentHover
	t.AccentPressed = p.AccentHover
	t.AccentText = p.AccentText
	t.InactiveAccent = p.Accent
	t.Danger = p.Red
	t.Warning = p.Amber
	t.Success = p.Green
	t.Selection = p.Accent.Alpha(0.28)
	t.Focus = p.AccentLine
	t.Radius = Radius
	t.FontSize = Fs
	return &t
}

// Accent is a preset id or a custom color "#rrggbb".
type Accent string

// AccentPreset is one of the accents Settings offers.
type AccentPreset struct {
	ID, Label   string
	Light, Dark string
}

// Accents are the presets, each with a light and a dark shade.
var Accents = []AccentPreset{
	{"amber", "琥珀", "#b7791f", "#e5a03a"},
	{"orange", "橙", "#c8601a", "#f08a3e"},
	{"red", "红", "#c63c3c", "#ef6a62"},
	{"pink", "粉", "#c93b78", "#ef7aac"},
	{"purple", "紫", "#7d4fc4", "#b18cf0"},
	{"blue", "蓝", "#1f6fd6", "#5a9cf8"},
	{"teal", "青", "#12808a", "#4cc2c6"},
	{"green", "绿", "#2f8a52", "#62c088"},
	{"graphite", "石墨", "#5c636d", "#a4a9b1"},
}

// DefaultAccent is amber.
const DefaultAccent Accent = "amber"

func isPreset(a Accent) bool {
	for _, p := range Accents {
		if p.ID == string(a) {
			return true
		}
	}
	return false
}

// ValidAccent reports whether a is a preset or a custom #rrggbb.
func ValidAccent(a Accent) bool {
	if isHex(string(a)) {
		return true
	}
	for _, p := range Accents {
		if p.ID == string(a) {
			return true
		}
	}
	return false
}

func isHex(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range strings.ToLower(s[1:]) {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func rgbOf(hex string) [3]float64 {
	var r, g, b int
	fmt.Sscanf(hex[1:], "%02x%02x%02x", &r, &g, &b)
	return [3]float64{float64(r), float64(g), float64(b)}
}

func toHex(c [3]float64) string {
	cl := func(v float64) int { return int(math.Round(math.Min(255, math.Max(0, v)))) }
	return fmt.Sprintf("#%02x%02x%02x", cl(c[0]), cl(c[1]), cl(c[2]))
}

// luminance is WCAG's relative luminance.
func luminance(hex string) float64 {
	lin := func(c float64) float64 {
		s := c / 255
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	c := rgbOf(hex)
	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}

func contrast(a, b float64) float64 { return (math.Max(a, b) + 0.05) / (math.Min(a, b) + 0.05) }

// TextOn is the text on a filled accent: white, or near-black when that reads better.
func TextOn(hex string) string {
	l := luminance(hex)
	if contrast(l, 1) >= contrast(l, luminance("#17140e")) {
		return "#ffffff"
	}
	return "#17140e"
}

// AccentShades returns a preset's shades, or a custom color brightened for
// dark mode when it is deep (src/lib/accent.ts).
func AccentShades(a Accent) struct{ Light, Dark string } {
	for _, p := range Accents {
		if p.ID == string(a) {
			return struct{ Light, Dark string }{p.Light, p.Dark}
		}
	}
	if !isHex(string(a)) {
		p := Accents[0]
		return struct{ Light, Dark string }{p.Light, p.Dark}
	}
	light := strings.ToLower(string(a))
	// Dark surfaces want a lighter shade; a color already light stays as it is.
	dark := light
	if luminance(light) < 0.18 {
		c := rgbOf(light)
		dark = toHex([3]float64{c[0] + (255-c[0])*0.28, c[1] + (255-c[1])*0.28, c[2] + (255-c[2])*0.28})
	}
	return struct{ Light, Dark string }{light, dark}
}
