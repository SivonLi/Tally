package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/locales"
)

type badgeTone int

const (
	toneNeutral badgeTone = iota
	toneAccent
	toneSuccess
	toneWarning
	toneDanger
)

type noticeTone int

const (
	noticeInfo noticeTone = iota
	noticeSuccess
	noticeWarning
	noticeDanger
)

const busyDelay = 250 * time.Millisecond

// panel 是实底语义卡片容器，采用主题 Surface 与 1px 柔和描边。
func panel(p uiPalette) ui.Element {
	return ui.Column().Style(
		s.Radius(uiRadius2XL),
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.border),
	)
}

// tableSurface 为数据表格与列表提供统一的实底圆角卡片承托，避免内容裸铺在画布背景上。
func tableSurface(p uiPalette, body func()) ui.Element {
	return panel(p).Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.Shrink(1),
		s.MinHeight(0),
		s.MinWidth(0),
		s.Overflow(s.Clip),
	).Children(body)
}

// scrollState 返回按容器标识缓存的持久化滚动状态，避免 ui.Dynamic 重建页面时滚动条弹回顶部。
func (a *app) scrollState(key string) *ui.ScrollState {
	if a.scrollStates == nil {
		a.scrollStates = map[string]*ui.ScrollState{}
	}
	st := a.scrollStates[key]
	if st == nil {
		st = ui.NewScrollState()
		a.scrollStates[key] = st
	}
	return st
}

// resetScrollState 重置指定滚动容器的保存位置（如切换到不同学生、教师或考试实体时）。
func (a *app) resetScrollState(keys ...string) {
	if a.scrollStates == nil {
		return
	}
	for _, key := range keys {
		delete(a.scrollStates, key)
	}
}

// pageScroll 渲染页面级纵向滚动容器：
// 通过负水平外边距将 12px 滚动条外推至页面留白槽，避免压盖卡片右边线与右对齐操作按钮，
// 并绑定持久化 ScrollState 防止状态刷新（a.bump）时跳回顶部。
func pageScroll(p uiPalette, key string, state *ui.ScrollState, body func()) ui.Element {
	t := p.theme
	sv := ui.ScrollView().KeepScrollbars(true).Style(
		s.AlignSelf(s.Stretch),
		s.Grow(1),
		s.Shrink(1),
		s.MinHeight(0),
		s.Margin(0, -t.Space(4)),
		s.Padding(0, t.Space(4)),
	)
	if key != "" {
		sv.Key(key)
	}
	if state != nil {
		sv.TrackScroll(state)
	}
	return sv.Children(body)
}

// panelScroll 渲染卡片/面板内部的纵向滚动容器，将滚动条留在卡片内边距槽中而不越出圆角边界。
func panelScroll(p uiPalette, key string, state *ui.ScrollState, body func()) ui.Element {
	t := p.theme
	sv := ui.ScrollView().Style(
		s.AlignSelf(s.Stretch),
		s.Grow(1),
		s.Shrink(1),
		s.MinHeight(0),
		s.Margin(0, -t.Space(3)),
		s.Padding(0, t.Space(3)),
	)
	if key != "" {
		sv.Key(key)
	}
	if state != nil {
		sv.TrackScroll(state)
	}
	return sv.Children(body)
}

// listCard 为内容自适应高度的列表提供实底圆角卡片容器，不在列表下方拉出多余空白。
func listCard(p uiPalette, body func()) ui.Element {
	return panel(p).Style(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Overflow(s.Clip),
	).Children(body)
}

// section 是页面内的平面分区，通过统一间距划分层次。
func section(p uiPalette, body func()) ui.Element {
	t := p.theme
	return ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(body)
}

func sectionRule(p uiPalette, body func()) ui.Element {
	t := p.theme
	return ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
		rule()
		body()
	})
}

func (a *app) languageSwitch() {
	tags := []string{"en", "zh-Hans"}
	chosen := 0
	if a.language == "zh-Hans" {
		chosen = 1
	}
	next := chosen
	segmentedField(&next, []string{i18n.Autonym("en"), i18n.Autonym("zh-Hans")},
		locales.LanguageLabel(), func() {
			if next >= 0 && next < len(tags) {
				a.language = tags[next]
				mygo.App.SetLocale(a.language)
				a.bump()
				a.bumpSettings()
			}
		})
}

// controlHeight 返回随系统文字缩放自适应的标准控件高度（默认 36 DIP）。
func controlHeight(t ui.Theme) float32 {
	return max(36, bodySize(t)*2.55)
}

// controlHeightLG 返回页面级主操作按钮高度。
func controlHeightLG(t ui.Theme) float32 {
	return controlHeight(t)
}

// tableRowHeight 返回随系统文字缩放自适应的表格行高（默认 40 DIP）。
func tableRowHeight(t ui.Theme) float32 {
	return max(40, bodySize(t)*2.75)
}

func pageHeading(p uiPalette, title, subtitle string, actions func()) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.End), s.Gap(t.Space(4))).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(1))).Children(func() {
				ui.Text(title).Style(
					s.FontSize(titleSize(t)),
					s.FontWeight(s.Medium),
					s.LineHeight(1.3),
					s.SingleLine(true),
					s.MinWidth(0),
					s.Shrink(1),
				).Tooltip(title).Role(ui.RoleHeading).Level(1)
				if subtitle != "" {
					ui.Text(subtitle).Style(
						s.FontSize(bodySize(t)),
						s.LineHeight(1.5),
						s.TextColor(p.muted),
						s.Pretty(true),
					)
				}
			})
			if actions != nil {
				ui.Row().Style(s.Wrap(true), s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(actions)
			}
		})
	})
}

func sectionHeading(p uiPalette, title string, count int) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Text(title).Style(
			s.FontSize(sectionSize(t)),
			s.FontWeight(s.Medium),
			s.LineHeight(1.3),
			s.SingleLine(true),
			s.MinWidth(0),
			s.Shrink(1),
		).Tooltip(title)
		if count >= 0 {
			ui.Text(formatInt(count)).Style(
				s.FontSize(captionSize(t)),
				s.TextColor(p.muted),
				s.FontFeatures("tnum"),
				s.NoShrink(true),
			)
		}
	})
}

func listPanel(p uiPalette, title string, count int, body func()) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Gap(t.Space(2))).
		Role(ui.RoleComplementary).Label(title).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				ui.Text(title).Style(
					s.FontSize(bodySize(t)),
					s.FontWeight(s.Semibold),
					s.SingleLine(true),
					s.MinWidth(0),
					s.Shrink(1),
				).Tooltip(title)
				ui.Text(formatInt(count)).Style(
					s.FontSize(captionSize(t)),
					s.TextColor(p.muted),
					s.FontFeatures("tnum"),
					s.NoShrink(true),
				)
			})
			body()
		})
}

var colorBadgeAccentFg = s.LightDark(s.Palette.Accent, s.Hex("#93C5FD"))

// badge 使用 MyGo 原生 ui.Badge 展示低饱和语义柔底与高对比文字的胶囊徽标。
func badge(p uiPalette, text string, tone badgeTone) {
	bg, fg, bd := colorBadgeNeutralBg, colorBadgeNeutralFg, p.border
	switch tone {
	case toneAccent:
		bg, fg, bd = p.accent.Alpha(0.12), colorBadgeAccentFg, p.accent.Alpha(0.24)
	case toneSuccess:
		bg, fg, bd = colorBadgeSuccessBg, colorBadgeSuccessFg, p.success.Alpha(0.24)
	case toneWarning:
		bg, fg, bd = colorBadgeWarningBg, colorBadgeWarningFg, p.warning.Alpha(0.24)
	case toneDanger:
		bg, fg, bd = colorBadgeDangerBg, colorBadgeDangerFg, p.danger.Alpha(0.24)
	}
	ui.Badge(text).Style(
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(bd),
		s.TextColor(fg),
		s.Padding(2, 9),
		s.Radius(uiRadiusFull),
		s.NoShrink(true),
	)
}

func statusBadge(p uiPalette, status string, label string) {
	switch status {
	case "published", "calculated", "ready", "assessed":
		badge(p, label, toneSuccess)
	case "imported", "applied", "scored":
		badge(p, label, toneAccent)
	case "draft", "pending", "stale":
		badge(p, label, toneWarning)
	default:
		badge(p, label, toneNeutral)
	}
}

func kindBadge(p uiPalette, kind string, label string) {
	if kind == "system" {
		badge(p, label, toneAccent)
		return
	}
	badge(p, label, toneNeutral)
}

func metric(p uiPalette, value, label string) {
	t := p.theme
	ui.Column().Style(s.Gap(t.Space(1))).Children(func() {
		ui.Text(value).Style(s.FontSize(titleSize(t)), s.FontWeight(s.Medium), s.FontFeatures("tnum"))
		ui.Text(label).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
	})
}

// metricInline 把一组数量排成一行，数值跟随正文字号，标签使用次要文字颜色。
func metricInline(p uiPalette, value uint64, label string) {
	t := p.theme
	ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1))).Children(func() {
		ui.Text(formatCount(int64(value))).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Semibold), s.FontFeatures("tnum"))
		ui.Text(label).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
	})
}

func noticeBanner(p uiPalette, tone noticeTone, text string, radius float32, borderAlpha float32) {
	text = localizeErrorMessage(text)
	t := p.theme
	accent, bg, icon := p.info, colorNoticeInfoBg, iconInfo
	switch tone {
	case noticeSuccess:
		accent, bg, icon = p.success, colorNoticeSuccessBg, iconCircleCheck
	case noticeWarning:
		accent, bg, icon = p.warning, colorNoticeWarningBg, iconAlert
	case noticeDanger:
		accent, bg, icon = p.danger, colorNoticeDangerBg, iconCircleX
	}
	ui.Row().Style(
		s.Gap(t.Space(3)),
		s.AlignSelf(s.Stretch),
		s.Align(s.Start),
		s.Radius(radius),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(accent.Alpha(borderAlpha)),
		s.Padding(t.Space(3), t.Space(4)),
	).Children(func() {
		ui.Row().Style(s.Height(t.Space(6)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(icon).Style(s.Width(iconSizeSM), s.Height(iconSizeSM), s.TextColor(accent))
		})
		ui.Text(text).Style(
			s.FontSize(bodySize(t)),
			s.LineHeight(1.5),
			s.TextColor(p.ink),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
			s.Pretty(true),
		).Selectable()
	})
}

// notice 渲染带状态图标与柔和语义底色的页面级提示条。
func notice(p uiPalette, tone noticeTone, text string) {
	noticeBanner(p, tone, text, uiRadiusXL, 0.24)
}

// inlineNotice 是卡片或弹窗内部的轻量语义提示条。
func inlineNotice(p uiPalette, tone noticeTone, text string) {
	noticeBanner(p, tone, text, uiRadiusLG, 0.18)
}

// errorState 在启动或存储不可用时展示带恢复动作的错误空状态。
func errorState(p uiPalette, title, detail string, onRetry, onSettings func()) {
	t := p.theme
	detail = localizeErrorMessage(detail)
	emptyState(p, iconAlert, title, detail, func() {
		ui.Row().Style(s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
			if onRetry != nil {
				primaryButton(locales.RetryLoad()).OnClick(onRetry)
			}
			if onSettings != nil {
				plainButton(locales.OpenSettings()).OnClick(onSettings)
			}
		})
	})
}

// cellText 渲染表格单行单元格文本：空值显示次要 "-"，非空值单行省略并提供完整 Tooltip。
func cellText(p uiPalette, value string) ui.Element {
	if strings.TrimSpace(value) == "" {
		return ui.Text("-").Style(s.TextColor(p.muted), s.SingleLine(true))
	}
	return ui.Text(value).Style(s.SingleLine(true)).Tooltip(value)
}

// mutedCellText 渲染表格次要颜色单行单元格文本。
func mutedCellText(p uiPalette, value string) ui.Element {
	if strings.TrimSpace(value) == "" {
		return ui.Text("-").Style(s.TextColor(p.muted), s.SingleLine(true))
	}
	return ui.Text(value).Style(s.TextColor(p.muted), s.SingleLine(true)).Tooltip(value)
}

func emptyState(p uiPalette, icon *ui.SVG, title, body string, action func()) {
	t := p.theme
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(t.Space(8))).Children(func() {
		ui.Column().Style(s.Gap(t.Space(1.5)), s.Align(s.Center)).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Width(iconSizeLG), s.Height(iconSizeLG), s.TextColor(p.muted))
			}
			if title != "" {
				ui.Text(title).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink), s.TextAlign(s.Center))
			}
			if body != "" {
				ui.Text(body).Style(
					s.FontSize(captionSize(t)),
					s.LineHeight(1.4),
					s.TextColor(p.muted),
					s.TextAlign(s.Center),
					s.Pretty(true),
					s.MaxWidth(t.Space(170)),
				)
			}
			if action != nil {
				ui.Row().Style(s.Margin(t.Space(2), 0, 0, 0)).Children(action)
			}
		})
	})
}

func smallEmptyState(p uiPalette, body string) {
	t := p.theme
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(t.Space(6))).Children(func() {
		ui.Text(body).Style(
			s.FontSize(captionSize(t)),
			s.LineHeight(1.4),
			s.TextColor(p.muted),
			s.TextAlign(s.Center),
			s.Pretty(true),
			s.MaxWidth(t.Space(170)),
		)
	})
}

func buttonMotion() s.Attr {
	return ui.Animate(&ui.Transition{
		Colors:    true,
		Pose:      true,
		Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
	})
}

// labelledButton 使用现代桌面实底按钮，支持 Accent 主按钮与带细边次按钮及平滑悬停/按压反馈。
func labelledButton(label string, icon *ui.SVG, primary bool) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	h := controlHeight(t)
	look := s.Of(
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.border),
		s.TextColor(p.ink),
		s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
		s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
	)
	if primary {
		look = s.Of(
			s.Background(p.accent),
			s.BorderWidth(0),
			s.TextColor(p.accentText),
			s.Hover(s.Background(s.Palette.AccentHover)),
			s.Pressed(s.Background(s.Palette.AccentPressed), s.Scale(0.98)),
		)
	}
	return ui.ButtonBase().Label(label).Style(
		s.Height(h),
		s.Padding(0, t.Space(3.5)),
		s.Radius(uiRadiusLG),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		look,
		buttonMotion(),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(t.Space(1.5))).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
			}
			ui.Text(label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
		})
	})
}

func plainButton(label string) ui.Element {
	return labelledButton(label, nil, false)
}

func primaryButton(label string) ui.Element {
	return labelledButton(label, nil, true)
}

// textButton 是轻量透明悬停文字按钮。
func textButton(label string) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	h := controlHeight(t)
	return ui.ButtonBase().Label(label).Style(
		s.Height(h),
		s.Padding(0, t.Space(3)),
		s.Radius(uiRadiusLG),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.Background(s.Transparent),
		s.TextColor(p.inkSecondary),
		s.Hover(s.Background(p.hover), s.TextColor(p.ink)),
		s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
		buttonMotion(),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
	})
}

// dangerButton 是柔红底、红字、细描边的危险动作按钮。
func dangerButton(label string) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	h := controlHeight(t)
	return ui.ButtonBase().Label(label).Style(
		s.Height(h),
		s.Padding(0, t.Space(3.5)),
		s.Radius(uiRadiusLG),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.Background(colorDangerBtnBg),
		s.BorderWidth(1),
		s.BorderColor(colorDangerBtnBorder),
		s.TextColor(colorDangerBtnFg),
		s.Hover(s.Background(colorDangerBtnHover)),
		s.Pressed(s.Background(colorDangerBtnPress), s.Scale(0.98)),
		buttonMotion(),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
	})
}

func dangerIconButton(icon *ui.SVG, label string) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	h := controlHeight(t)
	return ui.ButtonBase().Label(label).Tooltip(label).Style(
		s.Width(h),
		s.Height(h),
		s.Padding(0),
		s.Radius(uiRadiusLG),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(colorDangerBtnBg),
		s.BorderWidth(1),
		s.BorderColor(colorDangerBtnBorder),
		s.TextColor(colorDangerBtnFg),
		s.Hover(s.Background(colorDangerBtnHover)),
		s.Pressed(s.Background(colorDangerBtnPress), s.Scale(0.98)),
		buttonMotion(),
	).Children(func() {
		ui.Icon(icon).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
	})
}

// pageActionButton 是页面级主动作按钮。
func pageActionButton(label string) ui.Element {
	return labelledButton(label, nil, true)
}

func linkRow(p uiPalette, label string, body func()) ui.Element {
	t := p.theme
	return ui.ButtonBase().Label(label).Style(
		s.Width(s.Fill),
		s.MinHeight(t.Space(14)),
		s.Padding(t.Space(3), t.Space(3)),
		s.Radius(uiRadiusLG),
		s.Cursor(s.CursorPointer),
		s.TextColor(p.ink),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(body)
	})
}

// listRowButton 是用于列表项的透明背景行按钮，只设置无障碍名称，不插入重复视觉文本。
func listRowButton(label string) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	return ui.ButtonBase().Label(label).Style(
		s.Width(s.Fill),
		s.FontSize(bodySize(t)),
		s.Cursor(s.CursorPointer),
		s.Radius(uiRadiusLG),
		s.TextColor(p.ink),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
	)
}

// backButton 是统一带左箭头图标的实底返回按钮。
func backButton(p uiPalette) ui.Element {
	t := p.theme
	h := controlHeight(t)
	return ui.ButtonBase().Label(locales.Back()).Style(
		s.Height(h),
		s.Padding(0, t.Space(3)),
		s.Radius(uiRadiusLG),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.border),
		s.TextColor(p.ink),
		s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
		s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
		buttonMotion(),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1.5))).Children(func() {
			ui.Icon(iconArrowLeft).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
			ui.Text(locales.Back()).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
		})
	})
}

// progressBar 使用 MyGo 原生 ui.ProgressBar 展示进度（percent 为 0..100）。
func progressBar(p uiPalette, percent float32, label string) ui.Element {
	pct := min(max(percent, 0), 100)
	frac := float64(pct) / 100.0
	bar := ui.ProgressBar(frac).Style(s.Width(s.Fill))
	if label != "" {
		bar.Label(label)
	}
	return bar
}

// delayedBusy 在异步任务超过 250ms 后才显示加载指示器，避免短暂本地计算闪现。
func delayedBusy(busy bool, content func()) {
	if !busy {
		return
	}
	shown := ui.NewSignal(false)
	c := ui.Current()
	cancel := c.After(busyDelay, func() {
		shown.Set(true)
	})
	ui.OnCleanup(cancel)
	ui.Show(shown, content)
}

// rule 是 MyGo 原生横向分割线。
func rule() {
	ui.Divider()
}

// fieldSurfaceStyle 统一所有输入控件的实底表面、圆角（uiRadiusLG）、1px 边框与柔和悬停/聚焦过渡。
func fieldSurfaceStyle(p uiPalette, h float32) s.Attr {
	attrs := []s.Attr{
		s.Radius(uiRadiusLG),
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.border),
		s.TextColor(p.ink),
		s.Hover(s.BorderColor(p.borderStrong)),
		s.Focused(s.BorderColor(p.accent)),
		s.Invalid(s.BorderColor(p.danger)),
		ui.Animate(&ui.Transition{
			Colors:    true,
			Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
		}),
	}
	if h > 0 {
		attrs = append(attrs, s.Height(h))
	}
	return s.Of(attrs...)
}

// selectField 统一使用 ui.SelectBase，实底触发器搭配悬浮 Liquid Glass 滚动弹层。
func selectField(key string, value *string, labels []string, label string, onChange ...func()) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	sig := ui.NewSignal(*value)
	sel := ui.SelectBase(sig)
	el := sel.Trigger.Key(key).Label(label).Value(sig).
		Disabled(len(labels) == 0).
		Style(
			fieldSurfaceStyle(p, controlHeight(t)),
			s.Width(s.Fill),
			s.Padding(0, t.Space(3)),
			s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(t.Space(2)),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
			s.Pressed(s.Background(p.pressed)),
		).Children(func() {
		ui.Text(sig).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Icon(iconUpDown).Style(s.Width(14), s.Height(14), s.TextColor(p.muted), s.NoShrink(true))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(
			s.Padding(4), s.Radius(14), s.MinWidth(160), s.MaxHeight(320),
			s.Overflow(s.Scroll),
		).Material(glass.Glass{})
		for _, opt := range labels {
			opt := opt
			sel.Item(opt).Label(opt).Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
				s.Padding(6, 10), s.Radius(uiRadiusLG), s.Cursor(s.CursorPointer), s.NoShrink(true),
				s.Hover(s.Background(p.hover)),
			).Children(func() {
				ui.Text(func() string {
					if sig.Get() == opt {
						return "✓"
					}
					return ""
				}).Style(s.Width(12), s.NoShrink(true))
				ui.Text(opt).Style(s.SingleLine(true))
			})
		}
	})
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// searchField 使用 MyGo 原生 ui.SearchField，统一 36 DIP 高度与 uiRadiusLG 圆角。
func searchField(value *string, label, placeholder string, onChange ...func()) *ui.TextInputElement {
	p := uiPaletteFor()
	t := p.theme
	sig := ui.NewSignal(*value)
	el := ui.SearchField(sig).Placeholder(placeholder)
	el.Label(label).Style(fieldSurfaceStyle(p, controlHeight(t)), s.Width(s.Fill))
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// dateField 使用 MyGo 原生 ui.DateInput，与全站输入控件共享实底与边框规范。
func dateField(value *time.Time, label string, onChange ...func()) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	sig := ui.NewSignal(*value)
	el := ui.DateInput(sig).Label(label).Style(
		fieldSurfaceStyle(p, controlHeight(t)),
		s.Width(s.Fill),
		s.Padding(0, t.Space(3)),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
		s.Pressed(s.Background(p.pressed)),
	)
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// textField 使用 MyGo 原生 ui.TextInput，统一实底表面与边框聚焦态。
func textField(value *string, label, placeholder string, onChange ...func()) *ui.TextInputElement {
	p := uiPaletteFor()
	t := p.theme
	sig := ui.NewSignal(*value)
	el := ui.TextInput(sig).Placeholder(placeholder)
	el.Label(label).Style(fieldSurfaceStyle(p, controlHeight(t)), s.Width(s.Fill))
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// textAreaField 使用 MyGo 原生 ui.TextArea，统一实底表面与边框聚焦态。
func textAreaField(value *string, label, placeholder string, minRows, maxRows int, onChange ...func()) *ui.TextAreaElement {
	p := uiPaletteFor()
	sig := ui.NewSignal(*value)
	el := ui.TextArea(sig).Placeholder(placeholder)
	if minRows > 0 && maxRows >= minRows {
		el.Lines(minRows, maxRows)
	}
	el.Label(label).Style(fieldSurfaceStyle(p, 0), s.Width(s.Fill))
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// passwordField 使用 MyGo 原生 ui.TextInput.Password 搭配统一实底显示/隐藏按钮。
func passwordField(value *string, label, placeholder string, onChange ...func()) *ui.TextInputElement {
	p := uiPaletteFor()
	t := p.theme
	h := controlHeight(t)
	sig := ui.NewSignal(*value)
	hidden := ui.NewSignal(true)
	var input *ui.TextInputElement
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(1.5))).Children(func() {
		input = ui.TextInput(sig).Password(hidden).Placeholder(placeholder)
		input.Label(label).Style(fieldSurfaceStyle(p, h), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		input.OnChange(func() {
			*value = sig.Peek()
			for _, fn := range onChange {
				if fn != nil {
					fn()
				}
			}
		})
		ui.ButtonBase().
			Label(func() string {
				if hidden.Get() {
					return locales.ShowPassword()
				}
				return locales.HidePassword()
			}).
			Style(
				s.Width(h), s.Height(h), s.NoShrink(true), s.Radius(uiRadiusLG),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
				s.Background(p.panel), s.BorderWidth(1), s.BorderColor(p.border), s.TextColor(p.ink),
				s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
				s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
				buttonMotion(),
			).
			OnClick(func() {
				hidden.Set(!hidden.Peek())
			}).
			Children(func() {
				ui.Icon(func() *ui.SVG {
					if hidden.Get() {
						return iconEyeOff
					}
					return iconEye
				}).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
			})
	})
	return input
}

// numberField 使用 MyGo 原生 ui.NumberInput 数值输入控件。
func numberField(value *float64, lo, hi, step float64, label string, onChange ...func()) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	if step <= 0 {
		step = 1
	}
	sig := ui.NewSignal(*value)
	el := ui.NumberInput(sig, lo, hi, step).Label(label).Style(s.Height(controlHeight(t)), s.Align(s.Stretch))
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// intField 使用 MyGo 原生 ui.NumberInput（步长 1）输入整数。
func intField(value *int, lo, hi int, label string, onChange ...func()) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	sig := ui.NewSignal(float64(*value))
	el := ui.NumberInput(sig, float64(lo), float64(hi), 1).Label(label).Style(s.Height(controlHeight(t)), s.Align(s.Stretch))
	el.OnChange(func() {
		*value = int(math.Round(sig.Peek()))
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// segmentedField 使用 MyGo 原生 ui.Segmented 搭配高对比实底分段轨道与高亮滑块。
func segmentedField(selected *int, labels []string, label string, onChange ...func()) ui.Element {
	if len(labels) == 0 {
		return ui.Element{}
	}
	p := uiPaletteFor()
	t := p.theme
	cur := *selected
	if cur < 0 || cur >= len(labels) {
		cur = 0
		*selected = 0
	}
	sig := ui.NewSignal(cur)
	seg := ui.Segmented(sig, labels...)
	seg.Label(label).Style(
		s.Height(controlHeight(t)),
		s.Padding(3),
		s.Gap(2),
		s.Radius(uiRadiusLG),
		s.Background(p.segmentedTrack),
		s.BorderWidth(1),
		s.BorderColor(p.border),
	)
	for i := range labels {
		seg.Choice(i).Style(
			s.Radius(uiRadiusMD),
			s.Padding(0, t.Space(3)),
			s.TextColor(p.muted),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.hover.Alpha(0.6)), s.TextColor(p.ink)),
			s.Pressed(s.Background(p.pressed)),
			s.Checked(
				s.Background(p.elevated),
				s.TextColor(p.ink),
				s.FontWeight(s.Semibold),
				s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.14)}),
			),
			ui.Animate(&ui.Transition{
				Colors:    true,
				Shadow:    true,
				Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
			}),
		)
	}
	seg.OnChange(func() {
		*selected = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return seg.Element
}

// switchField 使用 MyGo 原生 ui.Switch 开关控件。
func switchField(value *bool, label string, onChange ...func()) ui.Element {
	sig := ui.NewSignal(*value)
	el := ui.Switch(sig, label).Label(label)
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// bareSwitchField 渲染不带重复可见文本的原生开关，仅保留无障碍名称，适用于左侧已有标签或表头的行内场景。
func bareSwitchField(value *bool, accessLabel string, onChange ...func()) ui.Element {
	sig := ui.NewSignal(*value)
	el := ui.Switch(sig, "").Label(accessLabel)
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// checkboxField 使用 MyGo 原生 ui.Checkbox 复选框控件。
func checkboxField(value *bool, label string, onChange ...func()) ui.Element {
	sig := ui.NewSignal(*value)
	el := ui.Checkbox(sig, label).Label(label)
	el.OnChange(func() {
		*value = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// toggleCodeOption 描述多选开关组的一个选项。
type toggleCodeOption struct {
	code  string
	label string
}

// toggleCodeGroup 使用 ui.ToggleBase 搭配实底胶囊与清晰选中态构建多选开关组。
func toggleCodeGroup(values *[]string, options []toggleCodeOption, label string, onChange ...func()) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	return ui.Row().Style(s.Wrap(true), s.Gap(8)).Role(ui.RoleGroup).Label(label).Children(func() {
		for _, option := range options {
			option := option
			active := ui.NewSignal(containsString(*values, option.code))
			ui.ToggleBase(active).Label(option.label).Style(
				s.Height(t.Space(8)),
				s.Padding(0, t.Space(3.5)),
				s.Radius(uiRadiusFull),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Background(p.panel),
				s.BorderWidth(1),
				s.BorderColor(p.border),
				s.TextColor(p.ink),
				s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
				s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
				s.When(active,
					s.Background(p.accent),
					s.BorderColor(p.accent),
					s.TextColor(p.accentText),
				),
				buttonMotion(),
			).OnChange(func() {
				if active.Peek() {
					if !containsString(*values, option.code) {
						*values = append(*values, option.code)
					}
				} else {
					filtered := make([]string, 0, len(*values))
					for _, existing := range *values {
						if existing != option.code {
							filtered = append(filtered, existing)
						}
					}
					*values = filtered
				}
				for _, fn := range onChange {
					if fn != nil {
						fn()
					}
				}
			}).Children(func() {
				ui.Text(option.label).Style(s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
			})
		}
	})
}

// formGroup 是表单卡片分组容器。
func formGroup(p uiPalette, title, desc string, extra func(), body func()) {
	t := p.theme
	panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(5)), s.Gap(t.Space(4))).Children(func() {
		if title != "" || desc != "" || extra != nil {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
					if title != "" {
						ui.Text(title).Style(
							s.FontSize(sectionSize(t)),
							s.FontWeight(s.Medium),
							s.LineHeight(1.3),
							s.TextColor(p.ink),
							s.SingleLine(true),
						)
					}
					if desc != "" {
						ui.Text(desc).Style(
							s.FontSize(captionSize(t)),
							s.LineHeight(1.4),
							s.TextColor(p.muted),
							s.Pretty(true),
						)
					}
				})
				if extra != nil {
					ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(extra)
				}
			})
			rule()
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4))).Children(body)
	})
}

// formFieldItem 是表单字段行：支持垂直（标签在上）或水平（标签在左、控件在右）两种排布。
func formFieldItem(p uiPalette, label, desc string, horizontal bool, control func()) {
	t := p.theme
	if horizontal {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(4))).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(1))).Children(func() {
				if label != "" {
					ui.Text(label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink))
				}
				if desc != "" {
					ui.Text(desc).Style(s.FontSize(captionSize(t)), s.LineHeight(1.4), s.TextColor(p.muted), s.Pretty(true))
				}
			})
			ui.Row().Style(s.NoShrink(true), s.Align(s.Center)).Children(control)
		})
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		if label != "" {
			ui.Text(label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink))
		}
		control()
		if desc != "" {
			ui.Text(desc).Style(s.FontSize(captionSize(t)), s.LineHeight(1.4), s.TextColor(p.muted), s.Pretty(true))
		}
	})
}

// dialogForm 承载弹窗内的垂直表单字段集合。
func (a *app) dialogForm(body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(body)
}

// dialogField 是弹窗内的垂直表单字段。
func (a *app) dialogField(_ string, label, desc string, control func()) {
	p := uiPaletteFor()
	formFieldItem(p, label, desc, false, control)
}

// stepsBar 是步骤条组件。
// 已核对 MyGo 1.0 官方组件清单，尚无内置步骤条控件，在此作为项目唯一薄封装实现。
func stepsBar(p uiPalette, labels []string, current int) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		for index, title := range labels {
			done := index < current
			active := index == current
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				var dotStyle s.Attr
				switch {
				case done, active:
					dotStyle = s.Of(s.Background(p.accent), s.TextColor(p.accentText))
				default:
					dotStyle = s.Of(s.Background(p.fill), s.BorderWidth(1), s.BorderColor(p.border), s.TextColor(p.muted))
				}
				ui.Box().Style(
					s.Width(24), s.Height(24), s.Radius(12),
					s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					dotStyle,
				).Children(func() {
					if done {
						ui.Icon(iconCheck).Style(s.Width(iconSizeXS), s.Height(iconSizeXS))
					} else {
						ui.Text(strconv.Itoa(index+1)).Style(s.FontSize(captionSize(t)), s.FontWeight(s.Semibold), s.FontFeatures("tnum"))
					}
				})
				textColor := p.muted
				weight := s.Regular
				if active || done {
					textColor = p.ink
				}
				if active {
					weight = s.Semibold
				}
				ui.Text(title).Style(s.FontSize(captionSize(t)), s.FontWeight(weight), s.TextColor(textColor), s.SingleLine(true))
			})
			if index < len(labels)-1 {
				ui.Box().Style(s.Grow(1), s.MinWidth(16), s.Height(1), s.Background(p.border))
			}
		}
	})
}

type actionListItem struct {
	Key         string
	Label       string
	Description string
	Extra       string
	Actions     func()
	OnClick     func()
}

// actionList 渲染轻量操作列表。
func actionList(p uiPalette, items []actionListItem, borderless bool, onSelect ...func(string)) {
	t := p.theme
	renderRows := func() {
		for index, item := range items {
			item := item
			if index > 0 {
				rule()
			}
			if item.Actions == nil {
				btn := ui.ButtonBase().Key("alist-"+item.Key).Label(item.Label).Style(
					s.Width(s.Fill),
					s.MinHeight(44),
					s.Padding(t.Space(2), t.Space(3)),
					s.Radius(uiRadiusLG),
					s.Cursor(s.CursorPointer),
					s.TextColor(p.ink),
					s.Hover(s.Background(p.hover)),
					s.Pressed(s.Background(p.pressed)),
				).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(1))).Children(func() {
							ui.Text(item.Label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink), s.SingleLine(true)).Tooltip(item.Label)
							if item.Description != "" {
								ui.Text(item.Description).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(item.Description)
							}
						})
						if item.Extra != "" {
							ui.Text(item.Extra).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true), s.NoShrink(true))
						}
					})
				})
				btn.OnClick(func() {
					if item.OnClick != nil {
						item.OnClick()
					}
					for _, fn := range onSelect {
						if fn != nil {
							fn(item.Key)
						}
					}
				})
				continue
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.MinHeight(44), s.Padding(t.Space(2), t.Space(3))).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(1))).Children(func() {
					ui.Text(item.Label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink), s.SingleLine(true)).Tooltip(item.Label)
					if item.Description != "" {
						ui.Text(item.Description).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(item.Description)
					}
				})
				if item.Extra != "" {
					ui.Text(item.Extra).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true), s.NoShrink(true))
				}
				ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(item.Actions)
			})
		}
	}
	if borderless {
		ui.Column().Style(s.Width(s.Fill)).Children(renderRows)
		return
	}
	panel(p).Style(s.Width(s.Fill), s.Radius(uiRadiusXL), s.Padding(4)).Children(renderRows)
}

const (
	modalWidthCompact float32 = 420
	modalWidthConfirm float32 = 480
	modalDefaultWidth float32 = 520
	modalWidthWide    float32 = 680
)

type modalProps struct {
	Key         string
	Title       string
	Width       float32
	OkText      string
	CancelText  string
	NoFooter    bool
	FixedBody   bool
	ScrollState *ui.ScrollState
	OnOk        func()
	OnClose     func()
}

var modalSpring = ui.Animation{Spring: ui.SpringOptions{Duration: uiDurationDialog, Bounce: 0.12}}

// modal 使用 MyGo 原生 ui.DialogBase 搭配 plugins/glass Liquid Glass 材质承载弹窗。
func modal(open *bool, props modalProps, content func()) {
	if !*open {
		return
	}
	p := uiPaletteFor()
	t := p.theme
	openSig := ui.NewSignal(true)
	dismiss := func() {
		if !*open {
			return
		}
		*open = false
		openSig.Set(false)
		if props.OnClose != nil {
			props.OnClose()
		}
	}
	ui.Watch(openSig.Get, func(isOpen, _ bool) {
		if !isOpen && *open {
			*open = false
			if props.OnClose != nil {
				props.OnClose()
			}
		}
	})
	width := props.Width
	if width == 0 {
		width = modalDefaultWidth
	}
	ui.DialogBase(openSig, func(backdrop, dlgPanel ui.Element) {
		backdrop.Style(
			s.Padding(t.Space(6)),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Background(s.RGBA(0, 0, 0, 0.24)),
		)
		dlgPanel.Style(
			s.Width(width),
			s.MaxWidth(s.Percent(100)),
			s.MaxHeight(s.Percent(92)),
			s.Padding(0),
			s.Radius(16),
			s.Overflow(s.Clip),
			s.Background(colorModalSurface),
			s.BorderWidth(1),
			s.BorderColor(p.border),
			s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: s.RGBA(0, 0, 0, 0.18)}),
			s.TextColor(p.ink),
			s.FontSize(bodySize(t)),
			s.Enter(s.Scale(0.96), s.Opacity(0)),
			s.Exit(s.Scale(0.96), s.Opacity(0)),
			ui.Animate(&ui.Transition{
				Pose:         true,
				Opacity:      true,
				Animation:    modalSpring,
				ExitDuration: uiDurationDialogExit,
				ExitEase:     ui.EaseIn,
			}),
		).Material(glass.Glass{})
		if props.Title != "" {
			ui.Row().Style(
				s.Width(s.Fill),
				s.MinHeight(t.Space(14)),
				s.Padding(t.Space(4), t.Space(6), t.Space(3), t.Space(6)),
				s.Align(s.Center),
				s.Gap(t.Space(3)),
			).Children(func() {
				ui.Text(props.Title).Style(
					s.FontSize(sectionSize(t)),
					s.FontWeight(s.Medium),
					s.LineHeight(1.3),
					s.Grow(1),
					s.Shrink(1),
					s.MinWidth(0),
					s.SingleLine(true),
				).Tooltip(props.Title)
				modalCloseButton().OnClick(dismiss)
			})
		}
		pad := s.Padding(0, t.Space(6), t.Space(5), t.Space(6))
		if props.Title == "" {
			pad = s.Padding(t.Space(6))
		}
		if props.FixedBody {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), pad).Children(content)
		} else {
			sv := ui.ScrollView().Style(s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
			if props.ScrollState != nil {
				sv.TrackScroll(props.ScrollState)
			}
			sv.Children(func() {
				ui.Column().Style(s.Width(s.Fill), pad).Children(content)
			})
		}
		if !props.NoFooter {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border), s.NoShrink(true))
			ui.Row().Style(
				s.Width(s.Fill),
				s.Wrap(true),
				s.Gap(t.Space(2)),
				s.Padding(t.Space(3), t.Space(6), t.Space(5), t.Space(6)),
				s.Justify(s.End),
			).Children(func() {
				plainButton(textOr(props.CancelText, locales.Close())).OnClick(dismiss)
				primaryButton(textOr(props.OkText, locales.Save())).OnClick(func() {
					if props.OnOk != nil {
						props.OnOk()
					}
				})
			})
		}
	})
}

// confirmDangerModal 使用 ui.DialogBase（RoleAlertDialog）搭配 Liquid Glass 确认不可恢复操作。
func confirmDangerModal(p uiPalette, _ string, open *bool, title, body, cancelText, confirmText string, onConfirm func(), onClose ...func()) {
	if !*open {
		return
	}
	t := p.theme
	openSig := ui.NewSignal(true)
	notifyClose := func() {
		for _, fn := range onClose {
			if fn != nil {
				fn()
			}
		}
	}
	dismiss := func() {
		if !*open {
			return
		}
		*open = false
		openSig.Set(false)
		notifyClose()
	}
	ui.Watch(openSig.Get, func(isOpen, _ bool) {
		if !isOpen && *open {
			*open = false
			notifyClose()
		}
	})
	ui.DialogBase(openSig, func(backdrop, dlgPanel ui.Element) {
		backdrop.Style(
			s.Padding(t.Space(6)),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Background(s.RGBA(0, 0, 0, 0.24)),
		)
		dlgPanel.Role(ui.RoleAlertDialog).Style(
			s.Width(modalWidthCompact),
			s.MaxWidth(s.Percent(100)),
			s.Padding(t.Space(6)),
			s.Radius(16),
			s.Gap(t.Space(3)),
			s.Overflow(s.Clip),
			s.Background(colorModalSurface),
			s.BorderWidth(1),
			s.BorderColor(p.border),
			s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: s.RGBA(0, 0, 0, 0.18)}),
			s.TextColor(p.ink),
			s.FontSize(bodySize(t)),
			s.Enter(s.Scale(0.96), s.Opacity(0)),
			s.Exit(s.Scale(0.96), s.Opacity(0)),
			ui.Animate(&ui.Transition{
				Pose:         true,
				Opacity:      true,
				Animation:    modalSpring,
				ExitDuration: uiDurationDialogExit,
				ExitEase:     ui.EaseIn,
			}),
		).Material(glass.Glass{})
		ui.Text(title).Style(
			s.FontSize(sectionSize(t)),
			s.FontWeight(s.Semibold),
			s.LineHeight(1.3),
			s.TextColor(p.ink),
		)
		if body != "" {
			ui.Text(body).Style(
				s.FontSize(bodySize(t)),
				s.LineHeight(1.5),
				s.TextColor(p.muted),
				s.Pretty(true),
			)
		}
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Gap(t.Space(2)), s.Padding(t.Space(2), 0, 0, 0)).Children(func() {
			plainButton(textOr(cancelText, locales.PlanCancel())).AutoFocus().OnClick(dismiss)
			dangerButton(confirmText).OnClick(func() {
				*open = false
				openSig.Set(false)
				if onConfirm != nil {
					onConfirm()
				}
			})
		})
	})
}

func modalCloseButton() ui.Element {
	p := uiPaletteFor()
	return ui.ButtonBase().Label(locales.Close()).Style(
		s.Width(32),
		s.Height(32),
		s.NoShrink(true),
		s.Radius(uiRadiusFull),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(p.fill),
		s.TextColor(p.inkSecondary),
		s.Hover(s.Background(p.hover), s.TextColor(p.ink)),
		s.Pressed(s.Background(p.pressed), s.Scale(0.95)),
		buttonMotion(),
	).Children(func() {
		ui.Icon(iconX).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
	})
}

var pageSizeOptions = []int{50, 100, 200, 500}

// normalizePageSize 返回合法的每页条数，未设置时默认 200。
func normalizePageSize(size int) int {
	for _, option := range pageSizeOptions {
		if size == option {
			return size
		}
	}
	return 200
}

// paginationBar 渲染带每页条数切换、范围统计与上一页/下一页的通用翻页栏。
func paginationBar(p uiPalette, keyPrefix string, page, pageSize *int, total int, onChange func()) {
	if total <= 0 {
		return
	}
	t := p.theme
	size := normalizePageSize(*pageSize)
	*pageSize = size
	totalPages := (total + size - 1) / size
	if totalPages < 1 {
		totalPages = 1
	}
	if *page >= totalPages {
		*page = totalPages - 1
	}
	if *page < 0 {
		*page = 0
	}
	start := *page*size + 1
	end := min((*page+1)*size, total)

	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2)), s.Padding(t.Space(1), 0, 0, 0)).Children(func() {
		ui.Text(fmt.Sprintf(locales.PaginationSummary(), formatInt(start), formatInt(end), formatInt(total))).
			Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
		ui.Spacer()
		labels := make([]string, 0, len(pageSizeOptions))
		chosen := ""
		for _, opt := range pageSizeOptions {
			lbl := fmt.Sprintf(locales.PaginationPerPageOption(), formatInt(opt))
			labels = append(labels, lbl)
			if opt == size {
				chosen = lbl
			}
		}
		nextSizeLabel := chosen
		selectField(keyPrefix+"-page-size", &nextSizeLabel, labels, locales.PaginationPageSize(), func() {
			for idx, lbl := range labels {
				if lbl == nextSizeLabel {
					*pageSize = pageSizeOptions[idx]
					*page = 0
					if onChange != nil {
						onChange()
					}
					break
				}
			}
		}).Style(s.Width(t.Space(40)))
		prev := plainButton(locales.PaginationPrev()).Disabled(*page <= 0)
		prev.OnClick(func() {
			*page--
			if onChange != nil {
				onChange()
			}
		})
		ui.Text(formatInt(*page+1)+" / "+formatInt(totalPages)).
			Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"), s.NoShrink(true))
		next := plainButton(locales.PaginationNext()).Disabled(*page >= totalPages-1)
		next.OnClick(func() {
			*page++
			if onChange != nil {
				onChange()
			}
		})
	})
}

func textOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// kpiCardProps 描述桌面端总览与模块页 KPI 指标卡的展示参数。
type kpiCardProps struct {
	Key       string
	Title     string
	Value     string
	Subtitle  string
	BadgeText string
	BadgeTone badgeTone
	Clickable bool
	OnClick   func()
}

// kpiCard 渲染数据台账指标卡。
// 已核对 MyGo 1.0 官方组件清单，无内置 KPI 复合卡片，在此统一封装数值等宽（tnum）、可选状态徽标与整卡点击。
func kpiCard(p uiPalette, props kpiCardProps) {
	t := p.theme
	renderBody := func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				ui.Text(props.Title).Style(
					s.FontSize(captionSize(t)),
					s.FontWeight(s.Medium),
					s.TextColor(p.muted),
					s.Grow(1),
					s.Shrink(1),
					s.MinWidth(0),
					s.SingleLine(true),
				).Tooltip(props.Title)
				if props.BadgeText != "" {
					badge(p, props.BadgeText, props.BadgeTone)
				} else if props.Clickable || props.OnClick != nil {
					ui.Icon(iconArrowRight).Style(s.Width(14), s.Height(14), s.TextColor(p.muted.Alpha(0.75)), s.NoShrink(true))
				}
			})
			ui.Text(props.Value).Style(
				s.FontSize(titleSize(t)),
				s.FontWeight(s.Semibold),
				s.FontFeatures("tnum"),
				s.TextColor(p.ink),
				s.SingleLine(true),
			).Tooltip(props.Value)
			if props.Subtitle != "" {
				ui.Text(props.Subtitle).Style(
					s.FontSize(captionSize(t)),
					s.TextColor(p.muted),
					s.SingleLine(true),
				).Tooltip(props.Subtitle)
			}
		})
	}
	key := props.Key
	if key == "" {
		key = "kpi-" + props.Title
	}
	if !props.Clickable && props.OnClick == nil {
		panel(p).Key(key).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Padding(t.Space(4)), s.Radius(uiRadiusXL)).Children(renderBody)
		return
	}
	btn := ui.ButtonBase().Key(key).Label(props.Title).Style(
		s.Grow(1),
		s.Shrink(1),
		s.MinWidth(0),
		s.Padding(t.Space(4)),
		s.Radius(uiRadiusXL),
		s.Cursor(s.CursorPointer),
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.border),
		s.TextColor(p.ink),
		s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong), s.Y(-1)),
		s.Pressed(s.Background(p.pressed), s.Scale(0.99)),
		buttonMotion(),
	).Children(renderBody)
	if props.OnClick != nil {
		btn.OnClick(props.OnClick)
	}
}

// returnContextBanner 渲染进入独立「数据导入」页后的一键返回上下文提示条。
func returnContextBanner(p uiPalette, contextText, returnLabel string, onReturn func()) {
	t := p.theme
	ui.Row().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(t.Space(3)),
		s.Padding(t.Space(2), t.Space(3)),
		s.Radius(uiRadiusXL),
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.border),
	).Children(func() {
		ui.Text(contextText).Style(
			s.FontSize(captionSize(t)),
			s.TextColor(p.muted),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
			s.SingleLine(true),
		).Tooltip(contextText)
		if onReturn != nil {
			plainButton(returnLabel).OnClick(onReturn)
		}
	})
}

// filterPillOption 描述轻量筛选胶囊条的一个可选项。
type filterPillOption struct {
	Key      string
	Label    string
	Count    int
	HasCount bool
}

// filterPillBar 渲染带可选计数的实底单选筛选胶囊条。
func filterPillBar(p uiPalette, active *string, options []filterPillOption, label string, onChange ...func()) {
	t := p.theme
	ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(1.5))).
		Role(ui.RoleGroup).Label(label).Children(func() {
		for _, opt := range options {
			opt := opt
			selected := *active == opt.Key
			sig := ui.NewSignal(selected)
			accessName := opt.Label
			if opt.HasCount {
				accessName = fmt.Sprintf(locales.LabelQualifier(), opt.Label, formatInt(opt.Count))
			}
			look := s.Of(
				s.Background(p.panel),
				s.BorderWidth(1),
				s.BorderColor(p.border),
				s.TextColor(p.ink),
				s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
				s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
			)
			if selected {
				look = s.Of(
					s.Background(p.accent),
					s.BorderWidth(1),
					s.BorderColor(p.accent),
					s.TextColor(p.accentText),
					s.Hover(s.Background(s.Palette.AccentHover), s.BorderColor(s.Palette.AccentHover)),
					s.Pressed(s.Background(s.Palette.AccentPressed), s.Scale(0.98)),
				)
			}
			pill := ui.ToggleBase(sig).Key("fpill-"+opt.Key).Label(accessName).Style(
				s.Height(t.Space(8)),
				s.Padding(0, t.Space(3.5)),
				s.Radius(uiRadiusFull),
				s.Gap(t.Space(2)),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				look,
				buttonMotion(),
			).Children(func() {
				ui.Text(opt.Label).Style(s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
				if opt.HasCount {
					countColor := p.muted
					if selected {
						countColor = p.accentText.Alpha(0.85)
					}
					ui.Text(formatInt(opt.Count)).Style(s.FontSize(captionSize(t)), s.FontFeatures("tnum"), s.TextColor(countColor), s.SingleLine(true))
				}
			})
			pill.OnChange(func() {
				if *active != opt.Key {
					*active = opt.Key
					for _, fn := range onChange {
						if fn != nil {
							fn()
						}
					}
				} else if !sig.Peek() {
					sig.Set(true)
				}
			})
		}
	})
}

// fileDropZoneProps 描述文件拖拽与点击选择区域的配置。
type fileDropZoneProps struct {
	Key         string
	Title       string
	ActiveTitle string
	Hint        string
	ButtonLabel string
	OnClick     func()
	OnDrop      func([]string)
}

// fileDropZone 渲染支持桌面文件拖拽与点击浏览的实底上传区。
func fileDropZone(p uiPalette, props fileDropZoneProps) {
	t := p.theme
	key := props.Key
	if key == "" {
		key = "file-drop-zone"
	}
	dragOver := ui.NewSignal(false)
	zone := ui.ButtonBase().Key(key).Label(textOr(props.ButtonLabel, props.Title)).Style(
		s.Width(s.Fill),
		s.MinHeight(t.Space(36)),
		s.Radius(uiRadius2XL),
		s.Padding(t.Space(6), t.Space(5)),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.borderStrong),
		s.TextColor(p.ink),
		s.Hover(s.Background(p.hover), s.BorderColor(p.accent.Alpha(0.6))),
		s.Pressed(s.Background(p.pressed)),
		s.When(dragOver, s.Background(p.accentSoft), s.BorderWidth(2), s.BorderColor(p.accent)),
		ui.Animate(&ui.Transition{
			Colors:    true,
			Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
		}),
	)
	zone.OnFileDragOver(func(over bool) {
		dragOver.Set(over)
	})
	zone.OnFileDrop(func(files []string) {
		dragOver.Set(false)
		if props.OnDrop != nil && len(files) > 0 {
			props.OnDrop(files)
		}
	})
	if props.OnClick != nil {
		zone.OnClick(props.OnClick)
	}
	zone.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Icon(iconUpload).Style(
				s.Width(iconSizeLG),
				s.Height(iconSizeLG),
				s.TextColor(p.muted),
				s.When(dragOver, s.TextColor(p.accent)),
			)
			ui.Text(func() string {
				if dragOver.Get() && props.ActiveTitle != "" {
					return props.ActiveTitle
				}
				return props.Title
			}).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Semibold), s.TextColor(p.ink), s.TextAlign(s.Center))
			if props.Hint != "" {
				ui.Text(props.Hint).Style(
					s.FontSize(captionSize(t)),
					s.LineHeight(1.4),
					s.TextColor(p.muted),
					s.TextAlign(s.Center),
					s.Pretty(true),
					s.MaxWidth(t.Space(140)),
				)
			}
			if props.ButtonLabel != "" {
				ui.Row().Style(
					s.Margin(t.Space(1), 0, 0, 0),
					s.Padding(0, t.Space(3.5)),
					s.Height(t.Space(8)),
					s.Radius(uiRadiusLG),
					s.Align(s.Center),
					s.Gap(t.Space(1.5)),
					s.Background(p.panel),
					s.BorderWidth(1),
					s.BorderColor(p.borderStrong),
					s.TextColor(p.ink),
					s.When(dragOver, s.BorderColor(p.accent), s.TextColor(p.accent)),
				).Children(func() {
					ui.Icon(iconFolder).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
					ui.Text(props.ButtonLabel).Style(s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
				})
			}
		})
	})
}

// detailInspectorHeader 渲染右侧分栏或抽屉顶部的统一标题、副标题与关闭按钮。
func detailInspectorHeader(p uiPalette, title, subtitle string, onClose func()) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(1))).Children(func() {
			ui.Text(title).Style(
				s.FontSize(sectionSize(t)),
				s.FontWeight(s.Semibold),
				s.LineHeight(1.3),
				s.TextColor(p.ink),
				s.SingleLine(true),
			).Tooltip(title)
			if subtitle != "" {
				ui.Text(subtitle).Style(
					s.FontSize(captionSize(t)),
					s.TextColor(p.muted),
					s.SingleLine(true),
				).Tooltip(subtitle)
			}
		})
		if onClose != nil {
			modalCloseButton().OnClick(onClose)
		}
	})
}

const sideDrawerDefaultWidth float32 = 520

// sideDrawerProps 描述右侧滑出详情抽屉的属性。
type sideDrawerProps struct {
	Key         string
	Title       string
	Subtitle    string
	Width       float32
	ScrollState *ui.ScrollState
}

// sideDrawer 使用 MyGo 原生 ui.DialogBase 渲染右侧滑出浮层抽屉，保持主表上下文可见。
func sideDrawer(open *bool, props sideDrawerProps, body func(), footer func(), onClose ...func()) {
	if !*open {
		return
	}
	p := uiPaletteFor()
	t := p.theme
	openSig := ui.NewSignal(true)
	notifyClose := func() {
		for _, fn := range onClose {
			if fn != nil {
				fn()
			}
		}
	}
	dismiss := func() {
		if !*open {
			return
		}
		*open = false
		openSig.Set(false)
		notifyClose()
	}
	ui.Watch(openSig.Get, func(isOpen, _ bool) {
		if !isOpen && *open {
			*open = false
			notifyClose()
		}
	})
	width := props.Width
	if width == 0 {
		width = sideDrawerDefaultWidth
	}
	ui.DialogBase(openSig, func(backdrop, drawerPanel ui.Element) {
		backdrop.Style(
			s.Padding(t.Space(3)),
			s.Align(s.End),
			s.Justify(s.Center),
			s.Background(s.RGBA(0, 0, 0, 0.24)),
		)
		drawerPanel.Style(
			s.Width(width),
			s.MaxWidth(s.Percent(92)),
			s.Height(s.Fill),
			s.Overflow(s.Clip),
			s.Radius(uiRadius2XL),
			s.Background(p.panel),
			s.BorderWidth(1),
			s.BorderColor(p.border),
			s.Shadow(s.BoxShadow{X: -6, Blur: 28, Color: s.RGBA(0, 0, 0, 0.16)}),
			s.TextColor(p.ink),
			s.FontSize(bodySize(t)),
			s.Enter(s.X(80)),
			s.Exit(s.X(80)),
			ui.Animate(&ui.Transition{
				Pose:         true,
				Animation:    ui.Animation{Duration: uiDurationDrawer, Ease: ui.EaseOut},
				ExitDuration: uiDurationDrawerExit,
				ExitEase:     ui.EaseIn,
			}),
		)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(4), t.Space(5), t.Space(3), t.Space(5))).Children(func() {
				detailInspectorHeader(p, props.Title, props.Subtitle, dismiss)
			})
			rule()
			sv := ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
			if props.ScrollState != nil {
				sv.TrackScroll(props.ScrollState)
			}
			sv.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(4), t.Space(5)), s.Gap(t.Space(3))).Children(body)
			})
			if footer != nil {
				rule()
				ui.Row().Style(
					s.Width(s.Fill),
					s.Wrap(true),
					s.Justify(s.End),
					s.Align(s.Center),
					s.Gap(t.Space(2)),
					s.Padding(t.Space(3), t.Space(5), t.Space(4), t.Space(5)),
				).Children(footer)
			}
		})
	})
}

// deltaText 渲染带语义色与等宽数字的差值文本：direction > 0 为上升/改善（绿），< 0 为下降（红），0 为持平（次要灰）。
func deltaText(p uiPalette, text string, direction int) ui.Element {
	t := p.theme
	color := p.muted
	weight := s.Regular
	if direction > 0 {
		color = p.successText
		weight = s.Semibold
	} else if direction < 0 {
		color = p.dangerText
		weight = s.Semibold
	}
	return ui.Text(text).Style(
		s.FontSize(bodySize(t)),
		s.FontWeight(weight),
		s.FontFeatures("tnum"),
		s.TextColor(color),
		s.SingleLine(true),
	)
}

type unsavedGuardAction int

const (
	unsavedGuardNone unsavedGuardAction = iota
	unsavedGuardStay
	unsavedGuardDiscard
	unsavedGuardSave
)

// unsavedGuardModal 使用 MyGo 原生 ui.Dialog 处理未保存草稿的三态保护弹窗，
// 默认焦点置于「留在当前页」，防止回车误触发放弃修改或保存。
func unsavedGuardModal(p uiPalette, key string, open *bool, title, body string, onAction func(unsavedGuardAction)) {
	if !*open {
		return
	}
	t := p.theme
	modal(open, modalProps{
		Key:      key,
		Title:    textOr(title, locales.UnsavedGuardTitle()),
		Width:    modalWidthConfirm,
		NoFooter: true,
		OnClose: func() {
			if onAction != nil {
				onAction(unsavedGuardStay)
			}
		},
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4))).Children(func() {
			ui.Text(textOr(body, locales.UnsavedGuardBody())).
				Style(s.FontSize(bodySize(t)), s.LineHeight(1.5), s.TextColor(p.inkSecondary), s.Pretty(true))
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				plainButton(locales.UnsavedGuardStay()).AutoFocus().OnClick(func() {
					*open = false
					if onAction != nil {
						onAction(unsavedGuardStay)
					}
				})
				dangerButton(locales.UnsavedGuardDiscard()).OnClick(func() {
					*open = false
					if onAction != nil {
						onAction(unsavedGuardDiscard)
					}
				})
				primaryButton(locales.UnsavedGuardSave()).OnClick(func() {
					*open = false
					if onAction != nil {
						onAction(unsavedGuardSave)
					}
				})
			})
		})
	})
}

// avatarBadge 渲染遵循 captionSize(t) 缩放的圆形头像徽章。
func avatarBadge(p uiPalette, text string, size float32) ui.Element {
	t := p.theme
	if size <= 0 {
		size = t.Space(8)
	}
	return ui.Box().Style(
		s.Width(size), s.Height(size), s.Radius(size/2),
		s.Align(s.Center), s.Justify(s.Center),
		s.Background(p.fill), s.BorderWidth(1), s.BorderColor(p.border),
		s.TextColor(p.muted),
	).Role(ui.RoleImage).Label(text).Children(func() {
		ui.Text(text).Style(s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.SingleLine(true)).AccessHidden(true)
	})
}

// scaledCheckbox 使用 MyGo 原生 ui.Checkbox。
func scaledCheckbox(_ uiPalette, checked *bool, label string, onChange ...func()) ui.Element {
	return checkboxField(checked, label, onChange...)
}

// scaledRadioGroup 使用 MyGo 原生 ui.RadioGroup 与 ui.Radio。
func scaledRadioGroup(p uiPalette, selected *string, options []string, label string, onChange ...func()) ui.Element {
	t := p.theme
	sig := ui.NewSignal(*selected)
	return ui.RadioGroup(func() {
		for _, option := range options {
			option := option
			ui.Radio(sig, option, option).OnChange(func() {
				*selected = sig.Peek()
				for _, fn := range onChange {
					if fn != nil {
						fn()
					}
				}
			})
		}
	}).Style(s.Gap(t.Space(2))).Label(label)
}

// tabBar 使用 MyGo 原生 ui.Tabs 配合横向滚动容器构建带统一 1px 底部基线的自适应标签栏。
func tabBar(p uiPalette, key string, selected *int, labels []string, label string, onChange ...func()) {
	if len(labels) == 0 {
		return
	}
	cur := *selected
	if cur < 0 || cur >= len(labels) {
		cur = 0
		*selected = 0
	}
	sig := ui.NewSignal(cur)
	ui.Column().Key(key + "-wrap").Style(s.Width(s.Fill)).
		Draw(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.border, 0)
		}).
		Children(func() {
			ui.ScrollView().Key(key+"-scroll").Scrollbars(false).Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Children(func() {
				tabs := ui.Tabs(sig, labels...)
				tabs.Key(key).Label(label)
				for i := range labels {
					tabs.Choice(i).Style(ui.Animate(&ui.Transition{
						Colors:    true,
						Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
					}))
				}
				tabs.OnChange(func() {
					*selected = sig.Peek()
					for _, fn := range onChange {
						if fn != nil {
							fn()
						}
					}
				})
			})
		})
}

// comboboxField 使用 MyGo 原生 ui.Combobox，统一实底表面与边框聚焦态。
func comboboxField(key string, selected *string, options []string, label string, onChange ...func()) *ui.TextInputElement {
	p := uiPaletteFor()
	t := p.theme
	sig := ui.NewSignal(*selected)
	el := ui.Combobox(sig, options)
	el.Key(key).Label(label).Style(fieldSurfaceStyle(p, controlHeight(t)), s.Width(s.Fill))
	el.OnChange(func() {
		*selected = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// collapsibleSection 使用 MyGo 原生 ui.Collapsible 折叠区控件。
func collapsibleSection(_ uiPalette, key string, open *bool, title string, body func(), onChange ...func()) ui.Element {
	sig := ui.NewSignal(*open)
	el := ui.Collapsible(title, sig, body).Key(key).Style(s.Width(s.Fill))
	el.OnChange(func() {
		*open = sig.Peek()
		for _, fn := range onChange {
			if fn != nil {
				fn()
			}
		}
	})
	return el
}

// keyValueRow 渲染无冒号的键值行，左标签次要色、右数值主墨色等宽对齐。
func keyValueRow(p uiPalette, label, value string) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
		ui.Text(label).Style(
			s.FontSize(captionSize(t)),
			s.TextColor(p.muted),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
			s.SingleLine(true),
		).Tooltip(label)
		ui.Text(dashOr(value)).Style(
			s.FontSize(bodySize(t)),
			s.FontWeight(s.Medium),
			s.TextColor(p.ink),
			s.FontFeatures("tnum"),
			s.NoShrink(true),
			s.SingleLine(true),
		).Tooltip(value)
	})
}

// tableColWidth 基于 ui.ShapeText 计算适应双语与 textScale 的表格列宽，并预留至少 20px 余量。
func tableColWidth(minWidth float32, header, sample string, extraChrome float32) float32 {
	p := uiPaletteFor()
	t := p.theme
	hl := ui.ShapeText(header, s.Of(s.Font(t.Font), s.FontSize(captionSize(t)), s.FontWeight(s.Medium)), 0)
	sl := ui.ShapeText(sample, s.Of(s.Font(t.Font), s.FontSize(bodySize(t)), s.FontWeight(s.Regular)), 0)
	need := max(hl.Width, sl.Width) + extraChrome + 20
	width := max(minWidth, need)
	return float32(math.Ceil(float64(width)/4) * 4)
}
