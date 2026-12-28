package main

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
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

// tableRowHeight 返回随系统文字缩放自适应的表格行高（默认 40 DIP）。
func tableRowHeight(t ui.Theme) float32 {
	return max(40, bodySize(t)*2.75)
}

// pageHeading renders the primary page header on the 4-step type scale (24px Semibold title).
func pageHeading(p uiPalette, title, subtitle string, actions func()) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceSM(t))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(spaceLG(t))).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceXS(t))).Children(func() {
				ui.Text(title).Style(
					s.FontSize(titleSize(t)),
					s.FontWeight(s.Semibold),
					s.LineHeight(1.25),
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
				ui.Row().Style(s.Wrap(true), s.NoShrink(true), s.Align(s.Center), s.Gap(spaceSM(t))).Children(actions)
			}
		})
	})
}

func sectionHeading(p uiPalette, title string, count int) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t))).Children(func() {
		ui.Text(title).Style(
			s.FontSize(sectionSize(t)),
			s.FontWeight(s.Semibold),
			s.LineHeight(1.35),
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

// badge renders a restrained tag using strictly the 5-color token palette (neutral / accent / danger).
func badge(p uiPalette, text string, tone badgeTone) {
	t := p.theme
	bg, fg, bd := p.hover, p.muted, p.border
	switch tone {
	case toneAccent, toneSuccess:
		bg, fg, bd = p.accentSoft, p.accent, p.accent.Alpha(0.28)
	case toneWarning, toneDanger:
		bg, fg, bd = p.dangerSoft, p.danger, p.danger.Alpha(0.28)
	}
	ui.Badge(text).Style(
		s.FontSize(captionSize(t)),
		s.FontWeight(s.Medium),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(bd),
		s.TextColor(fg),
		s.Padding(spaceXS(t), spaceSM(t)),
		s.Radius(uiRadiusMD),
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
	accent, bg, icon := p.accent, p.accentSoft, iconInfo
	switch tone {
	case noticeSuccess:
		accent, bg, icon = p.accent, p.accentSoft, iconCircleCheck
	case noticeWarning:
		accent, bg, icon = p.danger, p.dangerSoft, iconAlert
	case noticeDanger:
		accent, bg, icon = p.danger, p.dangerSoft, iconCircleX
	}
	ui.Row().Style(
		s.Gap(spaceMD(t)),
		s.AlignSelf(s.Stretch),
		s.Align(s.Start),
		s.Radius(radius),
		s.Background(bg),
		s.BorderWidth(1),
		s.BorderColor(accent.Alpha(borderAlpha)),
		s.Padding(spaceMD(t), spaceLG(t)),
	).Children(func() {
		ui.Row().Style(s.Height(spaceXL(t)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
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
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(space2XL(t))).Children(func() {
		ui.Column().Style(s.Gap(spaceSM(t)), s.Align(s.Center)).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Width(iconSizeLG), s.Height(iconSizeLG), s.TextColor(p.muted))
			}
			if title != "" {
				ui.Text(title).Style(s.FontSize(sectionSize(t)), s.FontWeight(s.Semibold), s.TextColor(p.ink), s.TextAlign(s.Center))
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
				ui.Row().Style(s.Margin(spaceSM(t), 0, 0, 0)).Children(action)
			}
		})
	})
}

func smallEmptyState(p uiPalette, body string) {
	t := p.theme
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(spaceXL(t))).Children(func() {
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
		s.Padding(0, spaceMD(t)),
		s.Radius(uiRadiusMD),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		look,
		s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
		buttonMotion(),
	).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(spaceSM(t))).Children(func() {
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

// textButton is a flat transparent button with hover feedback.
func textButton(label string) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	h := controlHeight(t)
	return ui.ButtonBase().Label(label).Style(
		s.Height(h),
		s.Padding(0, spaceMD(t)),
		s.Radius(uiRadiusMD),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.Background(s.Transparent),
		s.TextColor(p.muted),
		s.Hover(s.Background(p.hover), s.TextColor(p.ink)),
		s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
		buttonMotion(),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
	})
}

// dangerButton is built strictly from the danger color token.
func dangerButton(label string) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	h := controlHeight(t)
	return ui.ButtonBase().Label(label).Style(
		s.Height(h),
		s.Padding(0, spaceMD(t)),
		s.Radius(uiRadiusMD),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		s.Background(p.dangerSoft),
		s.BorderWidth(1),
		s.BorderColor(p.danger.Alpha(0.28)),
		s.TextColor(p.danger),
		s.Hover(s.Background(p.danger.Alpha(0.18)), s.BorderColor(p.danger.Alpha(0.45))),
		s.Pressed(s.Background(p.danger.Alpha(0.26)), s.Scale(0.98)),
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
		s.Radius(uiRadiusMD),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Cursor(s.CursorPointer),
		s.Background(p.dangerSoft),
		s.BorderWidth(1),
		s.BorderColor(p.danger.Alpha(0.28)),
		s.TextColor(p.danger),
		s.Hover(s.Background(p.danger.Alpha(0.18)), s.BorderColor(p.danger.Alpha(0.45))),
		s.Pressed(s.Background(p.danger.Alpha(0.26)), s.Scale(0.98)),
		buttonMotion(),
	).Children(func() {
		ui.Icon(icon).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
	})
}

func linkRow(p uiPalette, label string, body func()) ui.Element {
	t := p.theme
	return ui.ButtonBase().Label(label).Style(
		s.Width(s.Fill),
		s.MinHeight(t.Space(14)),
		s.Padding(spaceMD(t), spaceMD(t)),
		s.Radius(uiRadiusMD),
		s.Cursor(s.CursorPointer),
		s.TextColor(p.ink),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t))).Children(body)
	})
}

// backButton renders a solid surface back button.
func backButton(p uiPalette) ui.Element {
	t := p.theme
	h := controlHeight(t)
	return ui.ButtonBase().Label(locales.Back()).Style(
		s.Height(h),
		s.Padding(0, spaceMD(t)),
		s.Radius(uiRadiusMD),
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
		ui.Row().Style(s.Align(s.Center), s.Gap(spaceSM(t))).Children(func() {
			ui.Icon(iconArrowLeft).Style(s.Width(iconSizeSM), s.Height(iconSizeSM))
			ui.Text(locales.Back()).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.SingleLine(true))
		})
	})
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

// fieldSurfaceStyle unifies solid input surfaces on the 5-color palette and 6px control radius.
func fieldSurfaceStyle(p uiPalette, h float32) s.Attr {
	attrs := []s.Attr{
		s.Radius(uiRadiusMD),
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

// selectField uses ui.SelectBase with a crisp opaque surface dropdown (no translucent glass).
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
			s.MinWidth(t.Space(32)),
			s.Padding(0, spaceMD(t)),
			s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(spaceSM(t)),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
			s.Pressed(s.Background(p.pressed)),
		).Children(func() {
		ui.Text(sig).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Icon(iconUpDown).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
	})
	sel.Popup(func(popup ui.Element) {
		popup.Style(
			s.Padding(spaceXS(t)),
			s.Radius(uiRadiusLG),
			s.MinWidth(160),
			s.MaxHeight(320),
			s.Overflow(s.Scroll),
			s.Background(p.panel),
			s.BorderWidth(1),
			s.BorderColor(p.borderStrong),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: colorShadow}),
		)
		for _, opt := range labels {
			opt := opt
			sel.Item(opt).Label(opt).Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(spaceSM(t)),
				s.Padding(spaceSM(t), spaceMD(t)), s.Radius(uiRadiusMD), s.Cursor(s.CursorPointer), s.NoShrink(true),
				s.Hover(s.Background(p.hover)),
			).Children(func() {
				ui.Text(func() string {
					if sig.Get() == opt {
						return "✓"
					}
					return ""
				}).Style(s.Width(12), s.TextColor(p.accent), s.NoShrink(true))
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
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t))).Children(func() {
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
				s.Width(h), s.Height(h), s.NoShrink(true), s.Radius(uiRadiusMD),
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
		s.Padding(spaceXS(t)),
		s.Gap(spaceXS(t)),
		s.Radius(uiRadiusMD),
		s.Background(p.canvas),
		s.BorderWidth(1),
		s.BorderColor(p.border),
	)
	for i := range labels {
		seg.Choice(i).Style(
			s.Radius(uiRadiusSM),
			s.Padding(0, spaceMD(t)),
			s.BorderWidth(1),
			s.BorderColor(s.Transparent),
			s.TextColor(p.muted),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(p.hover), s.TextColor(p.ink)),
			s.Pressed(s.Background(p.pressed)),
			s.Checked(
				s.Background(p.panel),
				s.TextColor(p.ink),
				s.FontWeight(s.Semibold),
				s.BorderColor(p.border),
			),
			ui.Animate(&ui.Transition{
				Colors:    true,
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

// toggleCodeGroup uses restrained accent-soft active chips so scope filters never overpower primary CTAs.
func toggleCodeGroup(values *[]string, options []toggleCodeOption, label string, onChange ...func()) ui.Element {
	p := uiPaletteFor()
	t := p.theme
	return ui.Row().Style(s.Wrap(true), s.Gap(spaceSM(t))).Role(ui.RoleGroup).Label(label).Children(func() {
		for _, option := range options {
			option := option
			active := ui.NewSignal(containsString(*values, option.code))
			ui.ToggleBase(active).Label(option.label).Style(
				s.Height(space2XL(t)),
				s.Padding(0, spaceMD(t)),
				s.Radius(uiRadiusMD),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Cursor(s.CursorPointer),
				s.Background(p.panel),
				s.BorderWidth(1),
				s.BorderColor(p.border),
				s.TextColor(p.muted),
				s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong), s.TextColor(p.ink)),
				s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
				s.When(active,
					s.Background(p.accentSoft),
					s.BorderColor(p.accent),
					s.TextColor(p.accent),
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

// formGroup renders a standard card section with unified 16px padding and 16px Semibold heading.
func formGroup(p uiPalette, title, desc string, extra func(), body func()) {
	t := p.theme
	panel(p).Style(s.Width(s.Fill), s.Padding(spaceLG(t)), s.Gap(spaceLG(t))).Children(func() {
		if title != "" || desc != "" || extra != nil {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t))).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceXS(t))).Children(func() {
					if title != "" {
						ui.Text(title).Style(
							s.FontSize(sectionSize(t)),
							s.FontWeight(s.Semibold),
							s.LineHeight(1.35),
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
					ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(spaceSM(t))).Children(extra)
				}
			})
			rule()
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceLG(t))).Children(body)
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

// dialogForm holds vertical form fields inside a modal on the 16px spacing step.
func (a *app) dialogForm(body func()) {
	t := uiPaletteFor().theme
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceLG(t))).Children(body)
}

// dialogField 是弹窗内的垂直表单字段。
func (a *app) dialogField(_ string, label, desc string, control func()) {
	p := uiPaletteFor()
	formFieldItem(p, label, desc, false, control)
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
	panel(p).Style(s.Width(s.Fill), s.Radius(uiRadiusLG), s.Padding(spaceXS(t))).Children(renderRows)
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
	TitleFunc   func() string
	Width       float32
	OkText      string
	CancelText  string
	NoFooter    bool
	FixedBody   bool
	ScrollState *ui.ScrollState
	OnOk        func()
	OnClose     func()
}

var activeModalRev *ui.Signal[uint64]

// withModalRev 在主线程渲染弹窗槽位期间绑定对应的 rev 信号，使 modal/sideDrawer 保持外层 DialogBase 稳定挂载、
// 仅在内部 ui.Dynamic 响应状态更新，避免每次 bump 重播入场/退场透明动画。
func withModalRev(rev *ui.Signal[uint64], fn func()) {
	prev := activeModalRev
	activeModalRev = rev
	defer func() {
		activeModalRev = prev
	}()
	fn()
}

// modal renders a crisp, fully opaque surface dialog with solid scrim (no translucent glass bleed-through).
func modal(open *bool, props modalProps, content func()) {
	if !*open {
		return
	}
	slotRev := activeModalRev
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
	renderContent := content
	if slotRev != nil && content != nil {
		origContent := content
		renderContent = func() {
			ui.Dynamic(func() {
				slotRev.Get()
				origContent()
			})
		}
	}
	hasHeader := props.Title != "" || props.TitleFunc != nil
	ui.DialogBase(openSig, func(backdrop, dlgPanel ui.Element) {
		backdrop.Style(
			s.Padding(spaceXL(t)),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Background(colorScrim),
		)
		dlgPanel.Style(
			s.Width(width),
			s.MaxWidth(s.Percent(100)),
			s.MaxHeight(s.Percent(92)),
			s.Padding(0),
			s.Radius(uiRadiusLG),
			s.Overflow(s.Clip),
			s.Background(p.panel),
			s.BorderWidth(1),
			s.BorderColor(p.borderStrong),
			s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: colorShadow}),
			s.TextColor(p.ink),
			s.FontSize(bodySize(t)),
			s.Enter(s.Scale(0.98), s.Opacity(0)),
			s.Exit(s.Scale(0.98), s.Opacity(0)),
			ui.Animate(&ui.Transition{
				Pose:         true,
				Opacity:      true,
				Animation:    ui.Animation{Duration: uiDurationDialog, Ease: ui.EaseOut},
				ExitDuration: uiDurationDialogExit,
				ExitEase:     ui.EaseIn,
			}),
		)
		if hasHeader {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(spaceLG(t), spaceXL(t)),
				s.Align(s.Center),
				s.Gap(spaceMD(t)),
			).Children(func() {
				if props.TitleFunc != nil {
					ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						ui.Dynamic(func() {
							if slotRev != nil {
								slotRev.Get()
							}
							title := props.TitleFunc()
							ui.Text(title).Style(
								s.FontSize(sectionSize(t)),
								s.FontWeight(s.Semibold),
								s.LineHeight(1.35),
								s.Width(s.Fill),
								s.SingleLine(true),
							).Tooltip(title)
						})
					})
				} else {
					ui.Text(props.Title).Style(
						s.FontSize(sectionSize(t)),
						s.FontWeight(s.Semibold),
						s.LineHeight(1.35),
						s.Grow(1),
						s.Shrink(1),
						s.MinWidth(0),
						s.SingleLine(true),
					).Tooltip(props.Title)
				}
				modalCloseButton().OnClick(dismiss)
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border), s.NoShrink(true))
		}
		pad := s.Padding(spaceLG(t), spaceXL(t))
		if !hasHeader {
			pad = s.Padding(spaceXL(t))
		}
		if props.FixedBody {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), pad).Children(renderContent)
		} else {
			sv := ui.ScrollView().Style(s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
			if props.ScrollState != nil {
				sv.TrackScroll(props.ScrollState)
			}
			sv.Children(func() {
				ui.Column().Style(s.Width(s.Fill), pad).Children(renderContent)
			})
		}
		if !props.NoFooter {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border), s.NoShrink(true))
			ui.Row().Style(
				s.Width(s.Fill),
				s.Wrap(true),
				s.Gap(spaceSM(t)),
				s.Padding(spaceMD(t), spaceXL(t)),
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

// confirmDangerModal renders an opaque alert dialog for irreversible actions.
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
			s.Padding(spaceXL(t)),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Background(colorScrim),
		)
		dlgPanel.Role(ui.RoleAlertDialog).Style(
			s.Width(modalWidthCompact),
			s.MaxWidth(s.Percent(100)),
			s.Padding(spaceXL(t)),
			s.Radius(uiRadiusLG),
			s.Gap(spaceMD(t)),
			s.Overflow(s.Clip),
			s.Background(p.panel),
			s.BorderWidth(1),
			s.BorderColor(p.borderStrong),
			s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: colorShadow}),
			s.TextColor(p.ink),
			s.FontSize(bodySize(t)),
			s.Enter(s.Scale(0.98), s.Opacity(0)),
			s.Exit(s.Scale(0.98), s.Opacity(0)),
			ui.Animate(&ui.Transition{
				Pose:         true,
				Opacity:      true,
				Animation:    ui.Animation{Duration: uiDurationDialog, Ease: ui.EaseOut},
				ExitDuration: uiDurationDialogExit,
				ExitEase:     ui.EaseIn,
			}),
		)
		ui.Text(title).Style(
			s.FontSize(sectionSize(t)),
			s.FontWeight(s.Semibold),
			s.LineHeight(1.35),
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
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Gap(spaceSM(t)), s.Padding(spaceSM(t), 0, 0, 0)).Children(func() {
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

// tableFooterBar 渲染全应用数据表与列表页统一的底部状态栏（固定 28px 高度），
// 确保不同页面之间底部信息条高度、文字基准线与左右对齐节奏完全一致。
func tableFooterBar(p uiPalette, key string, left, right func()) {
	t := p.theme
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.MinHeight(t.Space(7)),
		s.Align(s.Center),
		s.Wrap(true),
		s.Gap(spaceSM(t)),
		s.NoShrink(true),
	)
	if key != "" {
		row.Key(key)
	}
	row.Children(func() {
		if left != nil {
			ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(spaceSM(t))).Children(left)
		}
		ui.Spacer()
		if right != nil {
			ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(spaceSM(t))).Children(right)
		}
	})
}

func textOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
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
		s.Radius(uiRadiusLG),
		s.Padding(spaceXL(t), spaceLG(t)),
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
					s.Margin(spaceXS(t), 0, 0, 0),
					s.Padding(0, spaceMD(t)),
					s.Height(space2XL(t)),
					s.Radius(uiRadiusMD),
					s.Align(s.Center),
					s.Gap(spaceSM(t)),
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
	slotRev := activeModalRev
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
	renderBody := body
	if slotRev != nil && body != nil {
		origBody := body
		renderBody = func() {
			ui.Dynamic(func() {
				slotRev.Get()
				origBody()
			})
		}
	}
	renderFooter := footer
	if slotRev != nil && footer != nil {
		origFooter := footer
		renderFooter = func() {
			ui.Dynamic(func() {
				slotRev.Get()
				origFooter()
			})
		}
	}
	ui.DialogBase(openSig, func(backdrop, drawerPanel ui.Element) {
		backdrop.Style(
			s.Padding(spaceMD(t)),
			s.Align(s.End),
			s.Justify(s.Center),
			s.Background(colorScrim),
		)
		drawerPanel.Style(
			s.Width(width),
			s.MaxWidth(s.Percent(92)),
			s.Height(s.Fill),
			s.Overflow(s.Clip),
			s.Radius(uiRadiusLG),
			s.Background(p.panel),
			s.BorderWidth(1),
			s.BorderColor(p.borderStrong),
			s.Shadow(s.BoxShadow{X: -6, Blur: 24, Color: colorShadow}),
			s.TextColor(p.ink),
			s.FontSize(bodySize(t)),
			s.Enter(s.X(40), s.Opacity(0)),
			s.Exit(s.X(40), s.Opacity(0)),
			ui.Animate(&ui.Transition{
				Pose:         true,
				Opacity:      true,
				Animation:    ui.Animation{Duration: uiDurationDialog, Ease: ui.EaseOut},
				ExitDuration: uiDurationDialogExit,
				ExitEase:     ui.EaseIn,
			}),
		)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(spaceLG(t), spaceXL(t))).Children(func() {
				detailInspectorHeader(p, props.Title, props.Subtitle, dismiss)
			})
			rule()
			sv := ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
			if props.ScrollState != nil {
				sv.TrackScroll(props.ScrollState)
			}
			sv.Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(spaceLG(t), spaceXL(t)), s.Gap(spaceMD(t))).Children(renderBody)
			})
			if renderFooter != nil {
				rule()
				ui.Row().Style(
					s.Width(s.Fill),
					s.Wrap(true),
					s.Justify(s.End),
					s.Align(s.Center),
					s.Gap(spaceSM(t)),
					s.Padding(spaceMD(t), spaceXL(t)),
				).Children(renderFooter)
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
