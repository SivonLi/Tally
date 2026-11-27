package main

import (
	"context"
	"fmt"
	"math"
	"strconv"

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

func (a *app) runCompareDrawer(c *ui.Context, p uiPalette) {
	t := p.theme
	subtitle := ""
	if ov := a.selectedAssessmentOverview(); ov != nil {
		subtitle = ov.ExamName
	}
	sideDrawer(c, &a.runCompareOpen, sideDrawerProps{
		Key:      "run-compare",
		Title:    locales.WorkbenchCompareTitle(),
		Subtitle: subtitle,
		Width:    680,
	}, func() {
		options := a.runOptions()
		baseLabel := a.runOptionLabelForID(a.runCompareBaseID)
		targetLabel := a.runOptionLabelForID(a.runCompareTargetID)
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.End).Gap(t.Space(3)).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(t.Space(50)).Gap(t.Space(1)).Children(func() {
				ui.Text(c, locales.WorkbenchCompareBase()).FontSize(captionSize(t)).TextColor(p.muted)
				nextBase := baseLabel
				selectField(c, "compare-base-run", &nextBase, options, locales.WorkbenchCompareBase()).FillWidth()
				if nextBase != baseLabel {
					if id, ok := a.runIDForLabel(nextBase); ok {
						a.runCompareBaseID = id
						a.reloadRunCompare()
					}
				}
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(t.Space(50)).Gap(t.Space(1)).Children(func() {
				ui.Text(c, locales.WorkbenchCompareTarget()).FontSize(captionSize(t)).TextColor(p.muted)
				nextTarget := targetLabel
				selectField(c, "compare-target-run", &nextTarget, options, locales.WorkbenchCompareTarget()).FillWidth()
				if nextTarget != targetLabel {
					if id, ok := a.runIDForLabel(nextTarget); ok {
						a.runCompareTargetID = id
						a.reloadRunCompare()
					}
				}
			})
		})
		if a.runCompareError != "" {
			notice(c, p, noticeDanger, a.runCompareError)
			return
		}
		diff := a.runCompareDiff
		if diff == nil {
			smallEmptyState(c, p, locales.WorkbenchCompareNoDiff())
			return
		}
		summary := fmt.Sprintf(locales.WorkbenchCompareSummary(),
			formatInt(diff.ChangedRowCount), formatInt(diff.ChangedTierCount), formatInt(diff.ChangedPersonalCount))
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
			ui.Text(c, summary).FontSize(captionSize(t)).TextColor(p.inkSecondary).
				FontFeatures("tnum").Grow(1).Shrink(1).MinWidth(0)
			checkboxField(c, &a.runCompareOnlyChanged, locales.WorkbenchCompareOnlyChanged())
		})
		ui.Row(c).Children(func() {
			segmentedField(c, &a.runCompareTab, []string{
				locales.AssessmentViewBySubject(),
				locales.AssessmentViewByTeacher(),
			}, locales.WorkbenchCompareTitle())
		})
		if diff.ChangedRowCount == 0 && diff.ChangedPersonalCount == 0 && a.runCompareOnlyChanged {
			smallEmptyState(c, p, locales.WorkbenchCompareNoDiff())
			return
		}
		if a.runCompareTab == 1 {
			a.runComparePersonalList(c, p, diff.Personal)
			return
		}
		a.runCompareRowList(c, p, diff.Rows)
	}, func() {
		if plainButton(c, locales.Close()).Clicked() {
			a.runCompareOpen = false
		}
	})
}

func (a *app) runCompareRowList(c *ui.Context, p uiPalette, rows []pipeline.RowDiff) {
	t := p.theme
	shown := 0
	ui.Column(c).FillWidth().Gap(0).Children(func() {
		for _, item := range rows {
			changed := math.Abs(item.TotalDelta) > 1e-6 || item.RankDelta != 0 || item.TierChanged || math.Abs(item.PointsDelta) > 1e-6 || item.Presence != "both"
			if a.runCompareOnlyChanged && !changed {
				continue
			}
			if shown > 0 {
				rule(c)
			}
			shown++
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Padding(t.Space(2), 0).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
						title := item.StatGroupName + " · " + subjectLabel(item.Subject)
						ui.Text(c, title).FontSize(bodySize(t)).FontWeight(500).TextColor(p.ink).SingleLine().Tooltip(title).Shrink(1).MinWidth(0)
						switch item.Presence {
						case "added":
							badge(c, p, locales.WorkbenchDiffAdded(), toneSuccess)
						case "removed":
							badge(c, p, locales.WorkbenchDiffRemoved(), toneDanger)
						}
					})
					if item.TeacherNames != "" {
						ui.Text(c, decodeNames(item.TeacherNames)).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
					}
				})
				ui.Column(c).AlignItems(ui.End).Gap(t.Space(0.5)).Shrink(0).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
						baseScoreStr := formatScore(item.BaseTotal)
						compScoreStr := formatScore(item.CompareTotal)
						switch item.Presence {
						case "added":
							baseScoreStr = "-"
						case "removed":
							compScoreStr = "-"
						}
						ui.Text(c, baseScoreStr+" → "+compScoreStr).
							FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
						deltaText(c, p, formatSignedDecimal(item.TotalDelta, 1), signOfFloat(item.TotalDelta))
					})
					ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
						switch item.Presence {
						case "added":
							if item.CompareRank > 0 {
								ui.Text(c, fmt.Sprintf("-→#%s", formatRank(item.CompareRank))).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
							}
							if item.CompareTier >= 0 {
								badge(c, p, levelLabel(item.CompareTier), toneSuccess)
							}
						case "removed":
							if item.BaseRank > 0 {
								ui.Text(c, fmt.Sprintf("#%s→-", formatRank(item.BaseRank))).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
							}
							if item.BaseTier >= 0 {
								badge(c, p, levelLabel(item.BaseTier), toneDanger)
							}
						default:
							rankStr := "="
							if item.RankDelta > 0 {
								rankStr = "↑" + formatInt(item.RankDelta)
							} else if item.RankDelta < 0 {
								rankStr = "↓" + formatInt(-item.RankDelta)
							}
							rankPair := fmt.Sprintf("#%s→#%s", formatRank(item.BaseRank), formatRank(item.CompareRank))
							deltaText(c, p, fmt.Sprintf(locales.LabelQualifier(), rankPair, rankStr), item.RankDelta)
							if item.TierChanged {
								baseTier := "-"
								if item.BaseTier >= 0 {
									baseTier = levelLabel(item.BaseTier)
								}
								compTier := "-"
								if item.CompareTier >= 0 {
									compTier = levelLabel(item.CompareTier)
								}
								badge(c, p, baseTier+"→"+compTier, toneWarning)
							}
						}
						if math.Abs(item.PointsDelta) > 1e-6 {
							deltaText(c, p, locales.ColumnPoints()+" "+formatSignedDecimal(item.PointsDelta, 1), signOfFloat(item.PointsDelta))
						}
					})
				})
			})
		}
	})
	if shown == 0 {
		smallEmptyState(c, p, locales.WorkbenchCompareNoDiff())
	}
}

func (a *app) runComparePersonalList(c *ui.Context, p uiPalette, items []pipeline.PersonalDiff) {
	t := p.theme
	shown := 0
	ui.Column(c).FillWidth().Gap(0).Children(func() {
		for _, item := range items {
			changed := math.Abs(item.ScoreDelta) > 1e-6 || item.Presence != "both"
			if a.runCompareOnlyChanged && !changed {
				continue
			}
			if shown > 0 {
				rule(c)
			}
			shown++
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Padding(t.Space(2), 0).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
						ui.Text(c, item.TeacherName).FontSize(bodySize(t)).FontWeight(500).TextColor(p.ink).SingleLine().Shrink(1).MinWidth(0)
						switch item.Presence {
						case "added":
							badge(c, p, locales.WorkbenchDiffAdded(), toneSuccess)
						case "removed":
							badge(c, p, locales.WorkbenchDiffRemoved(), toneDanger)
						}
					})
					ui.Text(c, subjectLabel(item.Subject)).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
				})
				baseScoreStr := formatScore(item.BaseScore)
				compScoreStr := formatScore(item.CompareScore)
				switch item.Presence {
				case "added":
					baseScoreStr = "-"
				case "removed":
					compScoreStr = "-"
				}
				ui.Text(c, baseScoreStr+" → "+compScoreStr).
					FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
				deltaText(c, p, formatSignedDecimal(item.ScoreDelta, 1), signOfFloat(item.ScoreDelta))
			})
		}
	})
	if shown == 0 {
		smallEmptyState(c, p, locales.WorkbenchCompareNoDiff())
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
