package main

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"

	"tally/internal/store"
	"tally/locales"
)

type qualityExamOverview struct {
	ExamID     int64
	ExamLabel  string
	CohortID   int64
	CohortName string
	GradeLevel string
	Issues     []store.ExamQualityIssue
}

func (a *app) qualityIssueText(issue store.ExamQualityIssue) string {
	switch issue.Code {
	case "missing_score":
		who := strings.TrimSpace(issue.ClassName + " " + issue.Name)
		if strings.TrimSpace(issue.StudentNo) != "" {
			who = fmt.Sprintf(locales.LabelQualifier(), issue.Name, issue.StudentNo)
		}
		if issue.Subject != "" && who != "" {
			return fmt.Sprintf(locales.ExamIssueMissingSubjectScore(), who, a.subjectName(issue.Subject, issue.Subject))
		}
		if who != "" {
			return fmt.Sprintf(locales.ExamQualityStudentMissingScoresNoID(), who)
		}
		return locales.PlanIssueMissingScore()
	case "missing_track", "missing_scores", "score_out_of_range",
		"zero_class_target", "missing_cutoff":
		return a.examQualityText(issue)
	default:
		return locales.ExamIssueUnknown()
	}
}

func (a *app) openQualityFix(overview qualityExamOverview, issue store.ExamQualityIssue) {
	if a.store == nil || issue.StudentNo == "" {
		return
	}
	ctx := context.Background()
	entries, _, err := a.store.ListStudents(ctx, store.StudentFilter{
		CohortID: overview.CohortID,
		Query:    issue.StudentNo,
		PageSize: 20,
	})
	if err != nil {
		a.examError = err.Error()
		a.bump()
		return
	}
	var matched *store.DataStudent
	for idx := range entries {
		if entries[idx].StudentNo == issue.StudentNo {
			matched = &entries[idx]
			break
		}
	}
	if matched == nil {
		a.openQualityIssue(overview, issue)
		return
	}
	a.qualityFixExamID = overview.ExamID
	a.qualityFixCohortID = overview.CohortID
	a.qualityFixExamName = overview.ExamLabel
	a.qualityFixStudentID = matched.ID
	a.qualityFixStudentNo = matched.StudentNo
	a.qualityFixStudentName = matched.Name
	a.qualityFixIssue = issue
	a.qualityFixTrack = matched.Track
	if a.qualityFixTrack == "" {
		for _, tr := range a.tracks {
			if tr.Enabled {
				a.qualityFixTrack = tr.Key
				break
			}
		}
	}
	a.qualityFixSubject = issue.Subject
	if a.qualityFixSubject == "" {
		for _, sub := range a.subjects {
			if sub.Enabled {
				a.qualityFixSubject = sub.Key
				break
			}
		}
	}
	a.qualityFixScore = 0
	a.qualityFixFlag = ""
	a.qualityFixError = ""
	a.qualityFixOpen = true
	a.bump()
}

func (a *app) qualityFixDrawer(p uiPalette) {
	subtitle := fmt.Sprintf("%s · %s", a.qualityFixExamName,
		fmt.Sprintf(locales.LabelQualifier(), a.qualityFixStudentName, a.qualityFixStudentNo))
	sideDrawer(&a.qualityFixOpen, sideDrawerProps{
		Key:         "quality-fix",
		Title:       locales.QualityFixInline(),
		Subtitle:    subtitle,
		Width:       460,
		ScrollState: a.scrollState("drawer-quality-fix"),
	}, func() {
		notice(p, noticeWarning, a.qualityIssueText(a.qualityFixIssue))
		if a.qualityFixError != "" {
			notice(p, noticeDanger, a.qualityFixError)
		}
		if a.qualityFixIssue.Code == "missing_track" {
			trackLabels := make([]string, 0, len(a.tracks))
			trackKeys := make([]string, 0, len(a.tracks))
			chosen := ""
			for _, tr := range a.tracks {
				if !tr.Enabled {
					continue
				}
				lbl := a.trackName(tr.Key, tr.Name)
				trackLabels = append(trackLabels, lbl)
				trackKeys = append(trackKeys, tr.Key)
				if tr.Key == a.qualityFixTrack {
					chosen = lbl
				}
			}
			if chosen == "" && len(trackLabels) > 0 {
				chosen = trackLabels[0]
				a.qualityFixTrack = trackKeys[0]
			}
			formFieldItem(p, locales.QualityFixTrackLabel(), "", false, func() {
				next := chosen
				selectField("quality-fix-track", &next, trackLabels, locales.QualityFixTrackLabel(), func() {
					for idx, lbl := range trackLabels {
						if lbl == next {
							a.qualityFixTrack = trackKeys[idx]
							break
						}
					}
				}).Style(s.Width(s.Fill))
			})
			return
		}
		subjLabels := make([]string, 0, len(a.subjects))
		subjKeys := make([]string, 0, len(a.subjects))
		chosenSubj := ""
		for _, sub := range a.subjects {
			if !sub.Enabled {
				continue
			}
			lbl := a.subjectName(sub.Key, sub.Name)
			subjLabels = append(subjLabels, lbl)
			subjKeys = append(subjKeys, sub.Key)
			if sub.Key == a.qualityFixSubject {
				chosenSubj = lbl
			}
		}
		if chosenSubj == "" && len(subjLabels) > 0 {
			chosenSubj = subjLabels[0]
			a.qualityFixSubject = subjKeys[0]
		}
		formFieldItem(p, locales.ColumnSubject(), "", false, func() {
			next := chosenSubj
			selectField("quality-fix-subject", &next, subjLabels, locales.ColumnSubject(), func() {
				for idx, lbl := range subjLabels {
					if lbl == next {
						if a.qualityFixSubject != subjKeys[idx] {
							a.qualityFixSubject = subjKeys[idx]
							a.bump()
						}
						break
					}
				}
			}).Style(s.Width(s.Fill))
		})
		flagKeys := []string{"", "absent", "violation", "cheating", "invalid"}
		flagLabels := []string{
			"-",
			a.examFlagName("absent"),
			a.examFlagName("violation"),
			a.examFlagName("cheating"),
			a.examFlagName("invalid"),
		}
		chosenFlag := flagLabels[0]
		for idx, k := range flagKeys {
			if k == a.qualityFixFlag {
				chosenFlag = flagLabels[idx]
				break
			}
		}
		formFieldItem(p, locales.QualityFixFlagLabel(), "", false, func() {
			next := chosenFlag
			selectField("quality-fix-flag", &next, flagLabels, locales.QualityFixFlagLabel(), func() {
				for idx, lbl := range flagLabels {
					if lbl == next {
						if a.qualityFixFlag != flagKeys[idx] {
							a.qualityFixFlag = flagKeys[idx]
							a.bump()
						}
						break
					}
				}
			}).Style(s.Width(s.Fill))
		})
		if a.qualityFixFlag == "" {
			maxMark := 150.0
			for _, sub := range a.subjects {
				if sub.Key == a.qualityFixSubject && sub.FullMark > 0 {
					maxMark = sub.FullMark
					break
				}
			}
			formFieldItem(p, locales.QualityFixScoreLabel(), "", false, func() {
				numberField(&a.qualityFixScore, 0, maxMark, 0.5, locales.QualityFixScoreLabel()).Style(s.Width(s.Fill))
			})
		}
	}, func() {
		plainButton(locales.PlanCancel()).OnClick(func() {
			a.qualityFixOpen = false
			a.bump()
		})
		primaryButton(locales.Save()).OnClick(func() {
			a.saveQualityFix()
		})
	}, a.bump)
}

func (a *app) saveQualityFix() {
	if a.store == nil || a.qualityFixStudentID == 0 {
		return
	}
	ctx := context.Background()
	var err error
	if a.qualityFixIssue.Code == "missing_track" {
		err = a.store.UpdateExamParticipantTrack(ctx, a.qualityFixExamID, a.qualityFixCohortID,
			a.qualityFixStudentID, a.qualityFixTrack)
	} else {
		var scorePtr *float64
		if a.qualityFixFlag == "" {
			v := a.qualityFixScore
			scorePtr = &v
		}
		err = a.store.UpdateExamScore(ctx, a.qualityFixExamID, a.qualityFixCohortID,
			a.qualityFixStudentID, a.qualityFixSubject, scorePtr, a.qualityFixFlag)
	}
	if err != nil {
		a.qualityFixError = err.Error()
		a.bump()
		return
	}
	a.qualityFixOpen = false
	a.qualityFixError = ""
	a.notifyMain(locales.QualityFixSaved())
	if a.selectedExamID == a.qualityFixExamID {
		a.reloadExamData(ctx)
	}
	a.reloadAssessments(ctx)
	a.reloadWorkspaceSummary(ctx)
	a.bump()
}

func (a *app) openQualityIssue(overview qualityExamOverview, issue store.ExamQualityIssue) {
	if a.store == nil {
		return
	}
	a.setExamSelectionState(overview.ExamID, overview.CohortID)
	a.examTab = qualityIssueTab(issue.Code)
	if issue.StudentNo != "" {
		a.examScoreQuery = issue.StudentNo
	}
	a.page = pageExams
	a.lastPage = pageExams
	a.reloadExamData(context.Background())
	a.bump()
}

func qualityIssueTab(code string) int {
	switch code {
	case "missing_track", "missing_scores", "missing_score", "score_out_of_range":
		return examTabScores
	case "missing_cutoff":
		return examTabCutoffs
	case "zero_class_target":
		return examTabTargets
	default:
		return examTabOps
	}
}
