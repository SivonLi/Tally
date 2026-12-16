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

// 预定义浅/深自适应语义令牌对，避免在每帧绘制中重复向 MyGo LightDark 表注册。
var (
	colorPanelMuted      = s.LightDark(s.Hex("#F1F3F6"), s.Hex("#202024"))
	colorFill            = s.LightDark(s.Hex("#EEF1F5"), s.Hex("#323236"))
	colorElevated        = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#34343B"))
	colorSegmentedTrack  = s.LightDark(s.Hex("#EBEEF3"), s.Hex("#1D1D21"))
	colorInkSecondary    = s.LightDark(s.Hex("#3F3F46"), s.Hex("#D4D4D8"))
	colorBadgeNeutralBg  = s.LightDark(s.Hex("#EEF0F4"), s.Hex("#36363D"))
	colorBadgeNeutralFg  = s.LightDark(s.Hex("#4B5563"), s.Hex("#E4E4E7"))
	colorModalSurface    = s.LightDark(s.RGBA(255, 255, 255, 0.94), s.RGBA(34, 34, 38, 0.94))
	colorBadgeSuccessBg  = s.LightDark(s.Hex("#ECFDF3"), s.RGBA(34, 197, 94, 0.16))
	colorBadgeSuccessFg  = s.LightDark(s.Hex("#15803D"), s.Hex("#86EFAC"))
	colorBadgeWarningBg  = s.LightDark(s.Hex("#FEF3C7"), s.RGBA(245, 158, 11, 0.16))
	colorBadgeWarningFg  = s.LightDark(s.Hex("#B45309"), s.Hex("#FCD34D"))
	colorBadgeDangerBg   = s.LightDark(s.Hex("#FEE2E2"), s.RGBA(239, 68, 68, 0.16))
	colorBadgeDangerFg   = s.LightDark(s.Hex("#B91C1C"), s.Hex("#FCA5A5"))
	colorNoticeInfoBg    = s.LightDark(s.Hex("#F0F6FF"), s.Hex("#1C2738"))
	colorNoticeSuccessBg = s.LightDark(s.Hex("#F0FDF4"), s.Hex("#162A1F"))
	colorNoticeWarningBg = s.LightDark(s.Hex("#FFFBEB"), s.Hex("#2C2214"))
	colorNoticeDangerBg  = s.LightDark(s.Hex("#FEF2F2"), s.Hex("#2D1A1C"))
	colorDangerBtnBg     = s.LightDark(s.Hex("#FEF2F2"), s.RGBA(239, 68, 68, 0.14))
	colorDangerBtnHover  = s.LightDark(s.Hex("#FEE2E2"), s.RGBA(239, 68, 68, 0.22))
	colorDangerBtnPress  = s.LightDark(s.Hex("#FECACA"), s.RGBA(239, 68, 68, 0.30))
	colorDangerBtnBorder = s.LightDark(s.Hex("#FECACA"), s.RGBA(239, 68, 68, 0.32))
	colorDangerBtnFg     = s.LightDark(s.Hex("#B91C1C"), s.Hex("#FCA5A5"))
)

// tallyLightTheme 返回浅色模式基础主题：极淡冷灰画布（#F6F7F9）+ 纯白卡片/控件表面（#FFFFFF）+ 柔和细描边。
func tallyLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#F6F7F9")
	t.Surface = s.Hex("#FFFFFF")
	t.SurfaceHover = s.Hex("#F0F2F5")
	t.SurfacePressed = s.Hex("#E6E9EF")
	t.Border = s.Hex("#E2E6EC")
	t.BorderStrong = s.Hex("#CBD2DC")
	t.Radius = uiRadiusLG
	t.Font = fonts.UIFontFamily
	t.ScrollbarStyle = ui.ScrollbarStyle{
		ThumbWidth: 6,
		TrackWidth: 12,
		MinLength:  32,
		Thumb:      s.RGBA(15, 23, 42, 0.22),
		Hover:      s.RGBA(15, 23, 42, 0.42),
		Active:     s.RGBA(15, 23, 42, 0.58),
	}
	return t
}

// tallyDarkTheme 返回深色模式基础主题：保持 Canvas (#18181b) < Surface (#27272a) < Elevated (#323236) 阶梯分明。
func tallyDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.BorderStrong = s.Hex("#52525B")
	t.Radius = uiRadiusLG
	t.Font = fonts.UIFontFamily
	t.ScrollbarStyle = ui.ScrollbarStyle{
		ThumbWidth: 6,
		TrackWidth: 12,
		MinLength:  32,
		Thumb:      s.RGBA(255, 255, 255, 0.22),
		Hover:      s.RGBA(255, 255, 255, 0.40),
		Active:     s.RGBA(255, 255, 255, 0.56),
	}
	return t
}

// applyNativeTheme 为当前窗口注入 MyGo 1.0 原生浅/深双色主题与内嵌字体族（Allo + 霞鹜文楷屏幕阅读版），
// 并响应系统的 TextScale、HighContrast、Accent 等无障碍偏好。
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

// uiPalette 是界面代码使用的 MyGo 原生语义调色板。
// 所有颜色均使用 style.Palette 或 LightDark 符号令牌，浅/深色切换在绘制期自动解析，组件内不包含深浅分支。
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
		panelMuted:     colorPanelMuted,
		panelHover:     s.Palette.SurfaceHover,
		elevated:       colorElevated,
		segmentedTrack: colorSegmentedTrack,
		fill:           colorFill,
		hover:          s.Palette.SurfaceHover,
		pressed:        s.Palette.SurfacePressed,
		border:         s.Palette.Border,
		borderStrong:   s.Palette.BorderStrong,
		focus:          s.Palette.Focus,
		ink:            s.Palette.Text,
		inkSecondary:   colorInkSecondary,
		muted:          s.Palette.TextMuted,
		faint:          s.Palette.TextMuted,
		accent:         s.Palette.Accent,
		accentText:     s.Palette.AccentText,
		accentSoft:     s.Palette.Accent.Alpha(0.12),
		accentInk:      s.Palette.Accent,
		danger:         s.Palette.Danger,
		dangerSoft:     s.Palette.Danger.Alpha(0.10),
		dangerText:     s.Palette.Danger,
		warning:        s.Palette.Warning,
		warningSoft:    s.Palette.Warning.Alpha(0.12),
		success:        s.Palette.Success,
		successSoft:    s.Palette.Success.Alpha(0.10),
		successText:    s.Palette.Success,
		info:           s.Palette.Accent,
		infoSoft:       s.Palette.Accent.Alpha(0.10),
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
