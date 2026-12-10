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

const (
	uiRadiusSM   float32 = 4
	uiRadiusMD   float32 = 6
	uiRadiusLG   float32 = 8
	uiRadiusXL   float32 = 10
	uiRadius2XL  float32 = 12
	uiRadiusFull float32 = 999

	uiDurationFast       = 120 * time.Millisecond
	uiDurationDialog     = 180 * time.Millisecond
	uiDurationDialogExit = 120 * time.Millisecond
	uiDurationDrawer     = 200 * time.Millisecond
	uiDurationDrawerExit = 140 * time.Millisecond

	baseBodySize     float32 = 14
	baseCaptionSize  float32 = 13
	baseSectionSize  float32 = 18
	baseHeadlineSize float32 = 24
)

// applyNativeTheme 为当前窗口注入 MyGo 1.0 原生浅/深双色主题与内嵌字体族（Allo + 霞鹜文楷屏幕阅读版），
// 并响应系统的 TextScale、HighContrast、Accent 等无障碍偏好。
func applyNativeTheme() {
	fonts.Register()
	c := ui.Current()
	ui.Effect(func() {
		prefs := c.Preferences()
		light := ui.LightTheme().WithPreferences(prefs)
		light.Font = fonts.UIFontFamily
		dark := ui.DarkTheme().WithPreferences(prefs)
		dark.Font = fonts.UIFontFamily
		c.SetThemes(light, dark)
	})
}

// uiPalette 是界面代码使用的 MyGo 原生语义调色板。
// 所有颜色均使用 style.Palette 符号令牌，浅/深色切换在绘制期自动解析，组件内不包含深浅分支。
type uiPalette struct {
	theme        ui.Theme
	canvas       s.Color
	panel        s.Color
	panelMuted   s.Color
	panelHover   s.Color
	fill         s.Color
	hover        s.Color
	pressed      s.Color
	border       s.Color
	borderStrong s.Color
	focus        s.Color
	ink          s.Color
	inkSecondary s.Color
	muted        s.Color
	faint        s.Color
	accent       s.Color
	accentText   s.Color
	accentSoft   s.Color
	accentInk    s.Color
	danger       s.Color
	dangerSoft   s.Color
	dangerText   s.Color
	warning      s.Color
	warningSoft  s.Color
	success      s.Color
	successSoft  s.Color
	successText  s.Color
	info         s.Color
	infoSoft     s.Color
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
		theme:        t,
		canvas:       s.Palette.Background,
		panel:        s.Palette.Surface,
		panelMuted:   s.Palette.Surface,
		panelHover:   s.Palette.SurfaceHover,
		fill:         s.Palette.Surface,
		hover:        s.Palette.SurfaceHover,
		pressed:      s.Palette.SurfacePressed,
		border:       s.Palette.Border,
		borderStrong: s.Palette.BorderStrong,
		focus:        s.Palette.Focus,
		ink:          s.Palette.Text,
		inkSecondary: s.Palette.Text,
		muted:        s.Palette.TextMuted,
		faint:        s.Palette.TextMuted,
		accent:       s.Palette.Accent,
		accentText:   s.Palette.AccentText,
		accentSoft:   s.Palette.Accent.Alpha(0.12),
		accentInk:    s.Palette.Accent,
		danger:       s.Palette.Danger,
		dangerSoft:   s.Palette.Danger.Alpha(0.10),
		dangerText:   s.Palette.Danger,
		warning:      s.Palette.Warning,
		warningSoft:  s.Palette.Warning.Alpha(0.12),
		success:      s.Palette.Success,
		successSoft:  s.Palette.Success.Alpha(0.10),
		successText:  s.Palette.Success,
		info:         s.Palette.Accent,
		infoSoft:     s.Palette.Accent.Alpha(0.10),
	}
}

// textScale 返回相对 14 DIP 基准字号的缩放比例，跟随系统文字缩放。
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
