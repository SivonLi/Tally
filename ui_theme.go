package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/fonts"
)

func init() {
	fonts.Register()
}

// Strict architectural scale constants:
//   - Spacing scale (6 steps on 4px grid): 4 / 8 / 12 / 16 / 24 / 32
//   - Type scale (4 steps): 12 (caption) / 14 (body) / 16 (section) / 24 (title)
//   - Radius scale (2 structural steps + pill): 6 (control) / 8 (surface) / 999 (pill)
const (
	uiRadiusSM   float32 = 4
	uiRadiusMD   float32 = 6
	uiRadiusLG   float32 = 8
	uiRadiusXL   float32 = 8
	uiRadius2XL  float32 = 8
	uiRadiusFull float32 = 999

	uiDurationFast       = 120 * time.Millisecond
	uiDurationDialog     = 160 * time.Millisecond
	uiDurationDialogExit = 110 * time.Millisecond
	uiDurationDrawer     = 180 * time.Millisecond
	uiDurationDrawerExit = 120 * time.Millisecond

	baseCaptionSize  float32 = 12
	baseBodySize     float32 = 14
	baseSectionSize  float32 = 16
	baseHeadlineSize float32 = 24
)

// Strict 5-color token palette (Light / Dark pairs, zero gradients):
//  1. tokenBg      — window canvas & recessed track
//  2. tokenSurface — elevated panels, cards, tables, inputs, modals
//  3. tokenInk     — primary foreground (muted text, borders, hover/press derive from ink alpha)
//  4. tokenAccent  — primary CTA, active selection, focus ring, positive emphasis
//  5. tokenDanger  — destructive actions, errors, alerts, negative delta
var (
	tokenBgLight      = s.Hex("#F4F5F7")
	tokenSurfaceLight = s.Hex("#FFFFFF")
	tokenInkLight     = s.Hex("#14161A")
	tokenAccentLight  = s.Hex("#2563EB")
	tokenDangerLight  = s.Hex("#DC2626")

	tokenBgDark      = s.Hex("#111215")
	tokenSurfaceDark = s.Hex("#1B1D22")
	tokenInkDark     = s.Hex("#F3F4F6")
	tokenAccentDark  = s.Hex("#3B82F6")
	tokenDangerDark  = s.Hex("#EF4444")

	// Derived surface-interaction & scrim tokens strictly blended from the 5 base tokens.
	colorScrim        = s.LightDark(tokenInkLight.Alpha(0.36), tokenBgDark.Alpha(0.68))
	colorShadow       = tokenBgDark.Alpha(0.32)
	colorModalSurface = s.Palette.Surface
)

// blendColor linearly mixes fg over bg by alpha (0..1) to produce an opaque surface state
// derived purely from the 5 base color tokens without introducing any new hue.
func blendColor(bg, fg s.Color, alpha float32) s.Color {
	inv := 1 - alpha
	return s.RGBA(
		uint8(float32(bg.R)*inv+float32(fg.R)*alpha+0.5),
		uint8(float32(bg.G)*inv+float32(fg.G)*alpha+0.5),
		uint8(float32(bg.B)*inv+float32(fg.B)*alpha+0.5),
		1,
	)
}

// tallyLightTheme returns the light theme built strictly from the 5 color tokens.
func tallyLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = tokenBgLight
	t.Surface = tokenSurfaceLight
	t.SurfaceHover = blendColor(tokenSurfaceLight, tokenInkLight, 0.05)
	t.SurfacePressed = blendColor(tokenSurfaceLight, tokenInkLight, 0.10)
	t.Border = blendColor(tokenSurfaceLight, tokenInkLight, 0.12)
	t.BorderStrong = blendColor(tokenSurfaceLight, tokenInkLight, 0.24)
	t.Text = tokenInkLight
	t.TextMuted = blendColor(tokenSurfaceLight, tokenInkLight, 0.62)
	t.Accent = tokenAccentLight
	t.AccentHover = blendColor(tokenAccentLight, tokenInkLight, 0.12)
	t.AccentPressed = blendColor(tokenAccentLight, tokenInkLight, 0.22)
	t.AccentText = tokenSurfaceLight
	t.Focus = tokenAccentLight
	t.Danger = tokenDangerLight
	t.Success = tokenAccentLight
	t.Warning = tokenDangerLight
	t.Radius = uiRadiusLG
	t.Spacing = 4
	t.FontSize = baseBodySize
	t.Font = fonts.UIFontFamily
	t.ScrollbarStyle = ui.ScrollbarStyle{
		ThumbWidth: 6,
		TrackWidth: 12,
		MinLength:  32,
		Thumb:      tokenInkLight.Alpha(0.20),
		Hover:      tokenInkLight.Alpha(0.38),
		Active:     tokenInkLight.Alpha(0.54),
	}
	return t
}

// tallyDarkTheme returns the dark theme built strictly from the 5 color tokens.
func tallyDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background = tokenBgDark
	t.Surface = tokenSurfaceDark
	t.SurfaceHover = blendColor(tokenSurfaceDark, tokenInkDark, 0.07)
	t.SurfacePressed = blendColor(tokenSurfaceDark, tokenInkDark, 0.13)
	t.Border = blendColor(tokenSurfaceDark, tokenInkDark, 0.12)
	t.BorderStrong = blendColor(tokenSurfaceDark, tokenInkDark, 0.24)
	t.Text = tokenInkDark
	t.TextMuted = blendColor(tokenSurfaceDark, tokenInkDark, 0.62)
	t.Accent = tokenAccentDark
	t.AccentHover = blendColor(tokenAccentDark, tokenInkDark, 0.12)
	t.AccentPressed = blendColor(tokenAccentDark, tokenBgDark, 0.16)
	t.AccentText = tokenInkDark
	t.Focus = tokenAccentDark
	t.Danger = tokenDangerDark
	t.Success = tokenAccentDark
	t.Warning = tokenDangerDark
	t.Radius = uiRadiusLG
	t.Spacing = 4
	t.FontSize = baseBodySize
	t.Font = fonts.UIFontFamily
	t.ScrollbarStyle = ui.ScrollbarStyle{
		ThumbWidth: 6,
		TrackWidth: 12,
		MinLength:  32,
		Thumb:      tokenInkDark.Alpha(0.20),
		Hover:      tokenInkDark.Alpha(0.38),
		Active:     tokenInkDark.Alpha(0.54),
	}
	return t
}

// applyNativeTheme injects Tally's 5-token light/dark themes and bundled font family into the window.
func applyNativeTheme() {
	fonts.Register()
	c := ui.Current()
	ui.Effect(func() {
		prefs := c.Preferences()
		light := tallyLightTheme().WithPreferences(prefs)
		dark := tallyDarkTheme().WithPreferences(prefs)
		c.SetThemes(light, dark)
	})
}

// uiPalette maps semantic slots strictly onto the 5 base color tokens (bg, surface, ink, accent, danger).
type uiPalette struct {
	theme          ui.Theme
	canvas         s.Color
	panel          s.Color
	panelMuted     s.Color
	panelHover     s.Color
	elevated       s.Color
	segmentedTrack s.Color
	fill           s.Color
	hover          s.Color
	pressed        s.Color
	border         s.Color
	borderStrong   s.Color
	focus          s.Color
	ink            s.Color
	inkSecondary   s.Color
	muted          s.Color
	faint          s.Color
	accent         s.Color
	accentText     s.Color
	accentSoft     s.Color
	accentInk      s.Color
	danger         s.Color
	dangerSoft     s.Color
	dangerText     s.Color
	warning        s.Color
	warningSoft    s.Color
	success        s.Color
	successSoft    s.Color
	successText    s.Color
	info           s.Color
	infoSoft       s.Color
}

func uiPaletteFor() uiPalette {
	c := ui.Current()
	var t ui.Theme
	if c != nil {
		if cur := ui.Untrack(c.Theme); cur != nil {
			t = *cur
		}
	}
	if t.Spacing <= 0 {
		t.Spacing = 4
	}
	if t.FontSize <= 0 {
		t.FontSize = baseBodySize
	}
	return uiPalette{
		theme:          t,
		canvas:         s.Palette.Background,
		panel:          s.Palette.Surface,
		panelMuted:     s.Palette.Background,
		panelHover:     s.Palette.SurfaceHover,
		elevated:       s.Palette.Surface,
		segmentedTrack: s.Palette.Background,
		fill:           s.Palette.SurfaceHover,
		hover:          s.Palette.SurfaceHover,
		pressed:        s.Palette.SurfacePressed,
		border:         s.Palette.Border,
		borderStrong:   s.Palette.BorderStrong,
		focus:          s.Palette.Focus,
		ink:            s.Palette.Text,
		inkSecondary:   s.Palette.TextMuted,
		muted:          s.Palette.TextMuted,
		faint:          s.Palette.TextMuted,
		accent:         s.Palette.Accent,
		accentText:     s.Palette.AccentText,
		accentSoft:     s.Palette.Accent.Alpha(0.12),
		accentInk:      s.Palette.Accent,
		danger:         s.Palette.Danger,
		dangerSoft:     s.Palette.Danger.Alpha(0.10),
		dangerText:     s.Palette.Danger,
		warning:        s.Palette.Danger,
		warningSoft:    s.Palette.Danger.Alpha(0.08),
		success:        s.Palette.Accent,
		successSoft:    s.Palette.Accent.Alpha(0.10),
		successText:    s.Palette.Accent,
		info:           s.Palette.Accent,
		infoSoft:       s.Palette.Accent.Alpha(0.10),
	}
}

// Spacing scale helpers (strict 6-step scale on 4px grid: 4 / 8 / 12 / 16 / 24 / 32).
func spaceXS(t ui.Theme) float32  { return t.Space(1) } // 4
func spaceSM(t ui.Theme) float32  { return t.Space(2) } // 8
func spaceMD(t ui.Theme) float32  { return t.Space(3) } // 12
func spaceLG(t ui.Theme) float32  { return t.Space(4) } // 16
func spaceXL(t ui.Theme) float32  { return t.Space(6) } // 24
func space2XL(t ui.Theme) float32 { return t.Space(8) } // 32

// textScale returns the ratio relative to the 14 DIP body baseline.
func textScale(t ui.Theme) float32 {
	if t.FontSize <= 0 {
		return 1
	}
	return t.FontSize / baseBodySize
}

func titleSize(t ui.Theme) float32 {
	return baseHeadlineSize * textScale(t)
}

func sectionSize(t ui.Theme) float32 {
	return baseSectionSize * textScale(t)
}

func bodySize(t ui.Theme) float32 {
	if t.FontSize <= 0 {
		return baseBodySize
	}
	return t.FontSize
}

func captionSize(t ui.Theme) float32 {
	return baseCaptionSize * textScale(t)
}
