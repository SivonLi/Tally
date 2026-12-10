package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/locales"
)

type prepStep struct {
	Kind  string
	Title string
	Body  string
	Count int
	Page  pageID
}

func (a *app) prepSteps() []prepStep {
	return []prepStep{
		{Kind: importer.KindClasses, Title: locales.PrepClasses(), Body: locales.PrepClassesBody(),
			Count: a.stageCounts.Classes, Page: pageCohorts},
		{Kind: importer.KindStudents, Title: locales.PrepStudents(), Body: locales.PrepStudentsBody(),
			Count: a.stageCounts.Students, Page: pageStudents},
		{Kind: importer.KindAssignments, Title: locales.PrepAssignments(), Body: locales.PrepAssignmentsBody(),
			Count: a.stageCounts.Assignments, Page: pageFaculty},
		{Kind: importer.KindBaselines, Title: locales.PrepBaselines(), Body: locales.PrepBaselinesBody(),
			Count: a.stageCounts.Baselines, Page: pageBaseline},
	}
}

func (a *app) prepPage(p uiPalette) {
	t := p.theme
	steps := a.prepSteps()
	done := 0
	next := -1
	for index, step := range steps {
		if step.Count > 0 {
			done++
		} else if next < 0 {
			next = index
		}
	}
	editable := a.stageEditable()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(5))).Children(func() {
		ui.Row().Style(s.Align(s.End), s.Gap(t.Space(3))).Children(func() {
			backButton(p).OnClick(func() {
				a.prepOpen = false
				a.bump()
			})
			ui.Column().Style(s.Grow(1), s.Gap(0)).Children(func() {
				ui.Text(locales.PrepTitle()).Style(s.FontSize(titleSize(t)), s.FontWeight(500)).
					Role(ui.RoleHeading).Level(1)
				ui.Text(locales.PrepSubtitle()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
			})
			ui.Textf(locales.ReadinessProgress(), formatInt(done), formatInt(len(steps))).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"))
		})
		percent := float32(0)
		if len(steps) > 0 {
			percent = float32(done) / float32(len(steps)) * 100
		}
		progressBar(p, percent, locales.ReadinessTitle()).Style(s.Width(s.Fill))
		if !editable {
			notice(p, noticeInfo, locales.StageReadOnly())
		}
		notice(p, noticeInfo, locales.ImportCenterGuideTwoFileTip())
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
				for index, step := range steps {
					index := index
					step := step
					a.prepRow(p, step, index, next, editable)
				}
			})
		})
	})
}

func (a *app) prepRow(p uiPalette, step prepStep, index, next int, editable bool) {
	t := p.theme
	rule()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(3), 0)).Children(func() {
		ui.Textf("%d", index+1).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.Width(t.Space(4)))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
			ui.Text(step.Title).Style(s.FontSize(bodySize(t)), s.FontWeight(600))
			ui.Text(step.Body).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Pretty(true))
		})
		switch {
		case step.Count > 0:
			ui.Text(formatInt(step.Count)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
			view := plainButton(locales.PrepView())
			view.Label(locales.PrepView() + " " + step.Title)
			view.OnClick(func() {
				a.prepOpen = false
				a.openBaseDataTabForKind(step.Kind)
				a.bump()
			})
		case !editable:
			ui.Text(locales.ReadinessMissing()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
		default:
			primary := index == next
			button := labelledButton(locales.PrepImport(), iconImports, primary)
			button.Label(locales.PrepImport() + " " + step.Title)
			button.OnClick(func() {
				a.openDataImport(step.Kind, 0, 0)
			})
		}
	})
}
