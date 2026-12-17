package main

import (
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func (a *app) dataStageReady() bool {
	return a.selectedCohort() != nil && a.selectedStage() != nil
}

func (a *app) detailRow(p uiPalette, label, value string) {
	t := p.theme
	shown := dashOr(value)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Text(label).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Width(t.Space(30)), s.NoShrink(true), s.SingleLine(true)).Tooltip(label)
		attrs := []s.Attr{s.FontSize(bodySize(t)), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)}
		if strings.TrimSpace(value) == "" {
			attrs = append(attrs, s.TextColor(p.muted))
		}
		text := ui.Text(shown).Style(attrs...)
		if strings.TrimSpace(value) != "" {
			text.Tooltip(value)
		}
	})
}

// summaryMetricRow 渲染左右对齐的弹性键值汇总行。
func (a *app) summaryMetricRow(p uiPalette, label, value string) {
	t := p.theme
	shown := dashOr(value)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
		ui.Text(label).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
		textColor := p.ink
		if strings.TrimSpace(value) == "" {
			textColor = p.muted
		}
		ui.Text(shown).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(textColor), s.NoShrink(true), s.SingleLine(true))
	})
}

func (a *app) detailPathRow(p uiPalette, label, path string) {
	t := p.theme
	shown := dashOr(path)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Text(label).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Width(t.Space(30)), s.NoShrink(true), s.SingleLine(true)).Tooltip(label)
		attrs := []s.Attr{s.FontSize(bodySize(t)), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)}
		if strings.TrimSpace(path) == "" {
			attrs = append(attrs, s.TextColor(p.muted))
		}
		text := ui.Text(shown).Style(attrs...).TruncateMiddle()
		if strings.TrimSpace(path) != "" {
			text.Tooltip(path)
		}
	})
}

func importStatusName(status string) string {
	switch status {
	case "undone":
		return locales.ImportStatusUndone()
	default:
		return locales.ImportStatusImported()
	}
}

func dataSourceLabel(runID int64, sheet string, row int) string {
	if runID == 0 {
		return locales.StudentSourceManual()
	}
	if sheet == "" {
		return fmt.Sprintf(locales.StudentSourceRun(), runID)
	}
	return fmt.Sprintf(locales.StudentSourceSheet(), sheet, row)
}

func importFileLabel(run store.ImportRun) string {
	if run.RelativePath != "" {
		parts := strings.Split(strings.ReplaceAll(run.RelativePath, "\\", "/"), "/")
		return parts[len(parts)-1]
	}
	if run.StoredPath != "" {
		parts := strings.Split(strings.ReplaceAll(run.StoredPath, "\\", "/"), "/")
		if base := parts[len(parts)-1]; !hashFileName(base) {
			return base
		}
	}
	for _, sheet := range run.Sheets {
		if sheet.Name != "" {
			return sheet.Name
		}
	}
	return importKindName(run.DataKind)
}

func hashFileName(name string) bool {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if len(base) != 64 {
		return false
	}
	for _, char := range base {
		if !strings.ContainsRune("0123456789abcdef", char) {
			return false
		}
	}
	return true
}
