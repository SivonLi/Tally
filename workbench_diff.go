package main

import (
	"context"
	"fmt"
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/pipeline"
	"tally/locales"
)

// openRunCompare 打开正式/试算版本对比抽屉，默认以最新正式版为基准、当前查看版本或最新试算版为对比对象。
func (a *app) openRunCompare() {
	if len(a.assessmentRuns) < 2 {
		return
	}
	baseID := a.latestOfficialRun().ID
	if baseID == 0 {
		baseID = a.assessmentRuns[len(a.assessmentRuns)-1].ID
	}
	targetID := a.assessmentRunID
	if targetID == 0 || targetID == baseID {
		for _, run := range a.assessmentRuns {
			if run.ID != baseID {
				targetID = run.ID
				break
			}
		}
	}
	a.runCompareBaseID = baseID
	a.runCompareTargetID = targetID
	a.runCompareTab = 0
	a.runCompareOnlyChanged = false
	a.runCompareOpen = true
	a.reloadRunCompare()
	a.bump()
}

func (a *app) reloadRunCompare() {
	if a.store == nil || a.runCompareBaseID == 0 || a.runCompareTargetID == 0 {
		a.runCompareDiff = nil
		return
	}
	diff, err := pipeline.DiffAssessmentRuns(context.Background(), a.store, a.selectedAssessmentID, a.runCompareBaseID, a.runCompareTargetID)
	if err != nil {
		a.runCompareError = err.Error()
		a.runCompareDiff = nil
		return
	}
	a.runCompareError = ""
	a.runCompareDiff = &diff
}

func (a *app) runCompareDrawer(p uiPalette) {
	t := p.theme
	subtitle := ""
	if ov := a.selectedAssessmentOverview(); ov != nil {
		subtitle = ov.ExamName
	}
	sideDrawer(&a.runCompareOpen, sideDrawerProps{
		Key:         "run-compare",
		Title:       locales.WorkbenchCompareTitle(),
		Subtitle:    subtitle,
		Width:       680,
		ScrollState: a.scrollState("drawer-run-compare"),
	}, func() {
		options := a.runOptions()
		baseLabel := a.runOptionLabelForID(a.runCompareBaseID)
		targetLabel := a.runOptionLabelForID(a.runCompareTargetID)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.End), s.Gap(t.Space(3))).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(50)), s.Gap(t.Space(1))).Children(func() {
				ui.Text(locales.WorkbenchCompareBase()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
				nextBase := baseLabel
				selectField("compare-base-run", &nextBase, options, locales.WorkbenchCompareBase(), func() {
					if nextBase != baseLabel {
						if id, ok := a.runIDForLabel(nextBase); ok {
							a.runCompareBaseID = id
							a.reloadRunCompare()
							a.bump()
						}
					}
				}).Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(50)), s.Gap(t.Space(1))).Children(func() {
				ui.Text(locales.WorkbenchCompareTarget()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
				nextTarget := targetLabel
				selectField("compare-target-run", &nextTarget, options, locales.WorkbenchCompareTarget(), func() {
					if nextTarget != targetLabel {
						if id, ok := a.runIDForLabel(nextTarget); ok {
							a.runCompareTargetID = id
							a.reloadRunCompare()
							a.bump()
						}
					}
				}).Style(s.Width(s.Fill))
			})
		})
		if a.runCompareError != "" {
			notice(p, noticeDanger, a.runCompareError)
			return
		}
		diff := a.runCompareDiff
		if diff == nil {
			smallEmptyState(p, locales.WorkbenchCompareNoDiff())
			return
		}
		summary := fmt.Sprintf(locales.WorkbenchCompareSummary(),
			formatInt(diff.ChangedRowCount), formatInt(diff.ChangedTierCount), formatInt(diff.ChangedPersonalCount))
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
			ui.Text(summary).Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			checkboxField(&a.runCompareOnlyChanged, locales.WorkbenchCompareOnlyChanged(), a.bump)
		})
		ui.Row().Children(func() {
			segmentedField(&a.runCompareTab, []string{
				locales.AssessmentViewBySubject(),
				locales.AssessmentViewByTeacher(),
			}, locales.WorkbenchCompareTitle(), a.bump)
		})
		if diff.ChangedRowCount == 0 && diff.ChangedPersonalCount == 0 && a.runCompareOnlyChanged {
			smallEmptyState(p, locales.WorkbenchCompareNoDiff())
			return
		}
		if a.runCompareTab == 1 {
			a.runComparePersonalList(p, diff.Personal)
			return
		}
		a.runCompareRowList(p, diff.Rows)
	}, func() {
		plainButton(locales.Close()).OnClick(func() {
			a.runCompareOpen = false
			a.bump()
		})
	}, a.bump)
}

func (a *app) runCompareRowList(p uiPalette, rows []pipeline.RowDiff) {
	t := p.theme
	shown := 0
	ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
		for _, item := range rows {
			changed := math.Abs(item.TotalDelta) > 1e-6 || item.RankDelta != 0 || item.TierChanged || math.Abs(item.PointsDelta) > 1e-6 || item.Presence != "both"
			if a.runCompareOnlyChanged && !changed {
				continue
			}
			if shown > 0 {
				rule()
			}
			shown++
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(2), 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						title := item.TeachingGroupName + " · " + subjectLabel(item.Subject)
						ui.Text(title).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(title)
						switch item.Presence {
						case "added":
							badge(p, locales.WorkbenchDiffAdded(), toneSuccess)
						case "removed":
							badge(p, locales.WorkbenchDiffRemoved(), toneDanger)
						}
					})
					if item.TeacherNames != "" {
						ui.Text(decodeNames(item.TeacherNames)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
					}
				})
				ui.Column().Style(s.Align(s.End), s.Gap(t.Space(0.5)), s.NoShrink(true)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1.5))).Children(func() {
						baseScoreStr := formatScore(item.BaseTotal)
						compScoreStr := formatScore(item.CompareTotal)
						switch item.Presence {
						case "added":
							baseScoreStr = "-"
						case "removed":
							compScoreStr = "-"
						}
						ui.Text(baseScoreStr+" → "+compScoreStr).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
						deltaText(p, formatSignedDecimal(item.TotalDelta, 1), signOfFloat(item.TotalDelta))
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						switch item.Presence {
						case "added":
							if item.CompareRank > 0 {
								ui.Textf("-→#%s", formatRank(item.CompareRank)).
									Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
							}
							if item.CompareTier >= 0 {
								badge(p, levelLabel(item.CompareTier), toneSuccess)
							}
						case "removed":
							if item.BaseRank > 0 {
								ui.Textf("#%s→-", formatRank(item.BaseRank)).
									Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
							}
							if item.BaseTier >= 0 {
								badge(p, levelLabel(item.BaseTier), toneDanger)
							}
						default:
							rankStr := "="
							if item.RankDelta > 0 {
								rankStr = "↑" + formatInt(item.RankDelta)
							} else if item.RankDelta < 0 {
								rankStr = "↓" + formatInt(-item.RankDelta)
							}
							rankPair := fmt.Sprintf("#%s→#%s", formatRank(item.BaseRank), formatRank(item.CompareRank))
							deltaText(p, fmt.Sprintf(locales.LabelQualifier(), rankPair, rankStr), item.RankDelta)
							if item.TierChanged {
								baseTier := "-"
								if item.BaseTier >= 0 {
									baseTier = levelLabel(item.BaseTier)
								}
								compTier := "-"
								if item.CompareTier >= 0 {
									compTier = levelLabel(item.CompareTier)
								}
								badge(p, baseTier+"→"+compTier, toneWarning)
							}
						}
						if math.Abs(item.PointsDelta) > 1e-6 {
							deltaText(p, locales.ColumnPoints()+" "+formatSignedDecimal(item.PointsDelta, 1), signOfFloat(item.PointsDelta))
						}
					})
				})
			})
		}
	})
	if shown == 0 {
		smallEmptyState(p, locales.WorkbenchCompareNoDiff())
	}
}

func (a *app) runComparePersonalList(p uiPalette, items []pipeline.PersonalDiff) {
	t := p.theme
	shown := 0
	ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
		for _, item := range items {
			changed := math.Abs(item.ScoreDelta) > 1e-6 || item.Presence != "both"
			if a.runCompareOnlyChanged && !changed {
				continue
			}
			if shown > 0 {
				rule()
			}
			shown++
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(2), 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Text(item.TeacherName).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.ink), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
						switch item.Presence {
						case "added":
							badge(p, locales.WorkbenchDiffAdded(), toneSuccess)
						case "removed":
							badge(p, locales.WorkbenchDiffRemoved(), toneDanger)
						}
					})
					ui.Text(subjectLabel(item.Subject)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
				})
				baseScoreStr := formatScore(item.BaseScore)
				compScoreStr := formatScore(item.CompareScore)
				switch item.Presence {
				case "added":
					baseScoreStr = "-"
				case "removed":
					compScoreStr = "-"
				}
				ui.Text(baseScoreStr+" → "+compScoreStr).
					Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
				deltaText(p, formatSignedDecimal(item.ScoreDelta, 1), signOfFloat(item.ScoreDelta))
			})
		}
	})
	if shown == 0 {
		smallEmptyState(p, locales.WorkbenchCompareNoDiff())
	}
}

func formatSignedDecimal(v float64, prec int) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "-"
	}
	if math.Abs(v) < 1e-6 {
		return strconv.FormatFloat(0, 'f', prec, 64)
	}
	if v > 0 {
		return "+" + strconv.FormatFloat(v, 'f', prec, 64)
	}
	return strconv.FormatFloat(v, 'f', prec, 64)
}

func signOfFloat(v float64) int {
	if v > 1e-6 {
		return 1
	}
	if v < -1e-6 {
		return -1
	}
	return 0
}
