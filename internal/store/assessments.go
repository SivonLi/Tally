package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"

	"tally/internal/assessment"
	"tally/internal/calc"
	"tally/internal/school"
)

var inputItemOrder = []string{
	"students", "scores", "cutoffs", "targets",
	"baseline", "assignments", "classes", "exclusions", "boundaries",
}

// FindAssessmentForExamCohort 只读查询一场考试中某个级的考核记录，不存在时返回 false 而不自动建档。
func (s *Store) FindAssessmentForExamCohort(ctx context.Context, examCohortID int64) (Assessment, bool, error) {
	existing, err := s.findAssessmentByExamCohort(ctx, examCohortID)
	if err == nil {
		return existing, true, nil
	}
	if errors.Is(err, ErrNotFound) {
		return Assessment{}, false, nil
	}
	return Assessment{}, false, err
}

// EnableAssessmentForExamCohort 为月考等尚未开启量化考核的考试按需建档，并初始化默认方案版本。
func (s *Store) EnableAssessmentForExamCohort(ctx context.Context, examCohortID int64) (Assessment, error) {
	assess, err := s.AssessmentForExamCohort(ctx, examCohortID)
	if err != nil {
		return Assessment{}, err
	}
	if assess.PlanVersion == 0 {
		if defaultPlan, pErr := s.EnsureDefaultPlan(ctx); pErr == nil && defaultPlan.ID > 0 {
			if _, uErr := s.db.Execute(ctx, `UPDATE assessments SET plan_version_id = ? WHERE id = ? AND COALESCE(plan_version_id, 0) = 0`,
				defaultPlan.ID, assess.ID); uErr != nil {
				return Assessment{}, uErr
			}
			assess.PlanVersion = defaultPlan.ID
		}
	}
	return assess, nil
}

// AssessmentForExamCohort 返回一场考试中某个级的考核记录，不存在时按需创建。
func (s *Store) AssessmentForExamCohort(ctx context.Context, examCohortID int64) (Assessment, error) {
	if existing, err := s.findAssessmentByExamCohort(ctx, examCohortID); err == nil {
		return existing, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Assessment{}, err
	}
	ecRows, err := s.db.Query(ctx, `SELECT id FROM exam_cohorts WHERE id = ?`, examCohortID)
	if err != nil {
		return Assessment{}, err
	}
	if len(ecRows.Values) == 0 {
		return Assessment{}, ErrNotFound
	}
	now := s.now().Format(time.RFC3339Nano)
	if _, err := s.db.Execute(ctx, `INSERT INTO assessments(exam_cohort_id, status, revision, created_at)
		VALUES (?, 'draft', 1, ?) ON CONFLICT(exam_cohort_id) DO NOTHING`, examCohortID, now); err != nil {
		return Assessment{}, err
	}
	return s.findAssessmentByExamCohort(ctx, examCohortID)
}

func (s *Store) findAssessmentByExamCohort(ctx context.Context, examCohortID int64) (Assessment, error) {
	rows, err := s.db.Query(ctx, `SELECT id, exam_cohort_id, COALESCE(plan_version_id, 0),
		status, COALESCE(current_run_id, 0), revision, created_at,
		EXISTS(SELECT 1 FROM archived_assessments aa WHERE aa.assessment_id = assessments.id)
		FROM assessments WHERE exam_cohort_id = ?`, examCohortID)
	if err != nil {
		return Assessment{}, err
	}
	if len(rows.Values) == 0 {
		return Assessment{}, ErrNotFound
	}
	createdAt, err := parseTime(rows.Values[0][6])
	if err != nil {
		return Assessment{}, err
	}
	return Assessment{
		ID:           intValue(rows.Values[0][0]),
		ExamCohortID: intValue(rows.Values[0][1]),
		PlanVersion:  intValue(rows.Values[0][2]),
		Status:       stringValue(rows.Values[0][3]),
		CurrentRunID: intValue(rows.Values[0][4]),
		Revision:     int(intValue(rows.Values[0][5])),
		Archived:     intValue(rows.Values[0][7]) != 0,
		CreatedAt:    createdAt,
	}, nil
}

// LoadAssessmentContext 读取考核关联的考试、级与阶段展示信息。
func (s *Store) LoadAssessmentContext(ctx context.Context, assessmentID int64) (AssessmentContext, error) {
	rows, err := s.db.Query(ctx, `SELECT a.id, a.exam_cohort_id, COALESCE(a.plan_version_id, 0),
		a.status, COALESCE(a.current_run_id, 0), a.revision, a.created_at,
		e.id, e.academic_year_start, e.term, e.exam_type, e.name, e.exam_date, e.sequence, e.status, e.created_at,
		ec.id, ec.cohort_id, ec.phase_at_exam,
		c.id, c.enrollment_year, c.graduation_year, c.current_phase, c.current_academic_year_start, c.graduated_at, c.created_at,
		EXISTS(SELECT 1 FROM archived_assessments aa WHERE aa.assessment_id = a.id),
		ec.roster_key
		FROM assessments a
		JOIN exam_cohorts ec ON ec.id = a.exam_cohort_id
		JOIN exams e ON e.id = ec.exam_id
		JOIN cohorts c ON c.id = ec.cohort_id
		WHERE a.id = ?`, assessmentID)
	if err != nil {
		return AssessmentContext{}, err
	}
	if len(rows.Values) == 0 {
		return AssessmentContext{}, ErrNotFound
	}
	r := rows.Values[0]
	assessCreated, err := parseTime(r[6])
	if err != nil {
		return AssessmentContext{}, err
	}
	examCreated, err := parseTime(r[15])
	if err != nil {
		return AssessmentContext{}, err
	}
	cohortGrad, err := nullableTime(r[24])
	if err != nil {
		return AssessmentContext{}, err
	}
	cohortCreated, err := parseTime(r[25])
	if err != nil {
		return AssessmentContext{}, err
	}

	phaseAtExam := stringValue(r[18])
	cohortPhase := stringValue(r[22])
	cohortStatus := "active"
	if cohortPhase == PhaseGraduated {
		cohortStatus = PhaseGraduated
	}
	cohortID := intValue(r[19])
	stagePhase := phaseForStage(phaseAtExam)
	examYear := int(intValue(r[8]))

	ac := AssessmentContext{
		Assessment: Assessment{
			ID:           intValue(r[0]),
			ExamCohortID: intValue(r[1]),
			PlanVersion:  intValue(r[2]),
			Status:       stringValue(r[3]),
			CurrentRunID: intValue(r[4]),
			Revision:     int(intValue(r[5])),
			Archived:     intValue(r[26]) != 0,
			CreatedAt:    assessCreated,
		},
		Exam: Exam{
			ID:                intValue(r[7]),
			AcademicYearStart: examYear,
			Term:              stringValue(r[9]),
			ExamType:          stringValue(r[10]),
			Name:              stringValue(r[11]),
			ExamDate:          stringValue(r[12]),
			Sequence:          int(intValue(r[13])),
			Status:            stringValue(r[14]),
			CreatedAt:         examCreated,
		},
		ExamCohort: ExamCohort{
			ID:                intValue(r[16]),
			ExamID:            intValue(r[7]),
			CohortID:          intValue(r[17]),
			StageID:           EncodeStageID(cohortID, stagePhase),
			GradeLevelAtExam:  phaseAtExam,
			RosterKey:         stringValue(r[27]),
			CohortName:        formatCohortLabel(int(intValue(r[20]))),
			EnrollmentYear:    int(intValue(r[20])),
			GraduationYear:    int(intValue(r[21])),
			AcademicYearStart: examYear,
		},
		Cohort: Cohort{
			ID:                       cohortID,
			EnrollmentYear:           int(intValue(r[20])),
			GraduationYear:           int(intValue(r[21])),
			CurrentPhase:             cohortPhase,
			CurrentAcademicYearStart: int(intValue(r[23])),
			GraduatedAt:              cohortGrad,
			Status:                   cohortStatus,
			CreatedAt:                cohortCreated,
		},
		Stage: CohortStage{
			ID:                EncodeStageID(cohortID, stagePhase),
			CohortID:          cohortID,
			AcademicYearStart: examYear,
			GradeLevel:        stagePhase,
			ReviewStatus:      "confirmed",
		},
		AcademicYear: school.AcademicYearLabel(examYear),
		Grade:        phaseAtExam,
	}
	return ac, nil
}

// LoadAssessmentData 读取一次考核参与量化计算所需的全部只读快照、基数、目标、分数线、统计组与任课数据。
func (s *Store) LoadAssessmentData(ctx context.Context, assessmentID int64) (BatchData, error) {
	ac, err := s.LoadAssessmentContext(ctx, assessmentID)
	if err != nil {
		return BatchData{}, err
	}
	cohortID := ac.ExamCohort.CohortID
	phase := phaseForStage(ac.ExamCohort.GradeLevelAtExam)
	rosterKey := ac.ExamCohort.RosterKey
	examTerm := strings.TrimSpace(ac.Exam.Term)

	data := BatchData{
		Batch: Batch{
			ID:                   assessmentID,
			AcademicYear:         ac.AcademicYear,
			Semester:             ac.Exam.Term,
			ExamType:             ac.Exam.ExamType,
			Grade:                ac.Grade,
			Status:               ac.Assessment.Status,
			CurrentPlanVersionID: ac.Assessment.PlanVersion,
			Revision:             ac.Assessment.Revision,
			CreatedAt:            ac.Assessment.CreatedAt,
		},
		ClassBaselines:            map[string]map[string]float64{},
		ClassBaselineRatios:       map[string]map[string]float64{},
		GradeBaselines:            map[string]float64{},
		ExcludedCompletionClasses: map[int64]bool{},
	}

	// 1. 行政班列表（按考试所在阶段与分期 + 参试快照中引用的班级，同时读取教材/试卷版本配置）。
	classRows, err := s.db.Query(ctx, `SELECT id, name, subject_variants_json FROM classes
		WHERE cohort_id = ? AND ((phase = ? AND roster_key = ?) OR id IN (
			SELECT DISTINCT class_id FROM exam_participants WHERE exam_cohort_id = ? AND class_id IS NOT NULL
		)) ORDER BY name`, cohortID, phase, rosterKey, ac.ExamCohort.ID)
	if err != nil {
		return BatchData{}, err
	}
	for _, r := range classRows.Values {
		var variants map[string]string
		if raw := strings.TrimSpace(stringValue(r[2])); raw != "" && raw != "{}" {
			_ = json.Unmarshal([]byte(raw), &variants)
		}
		data.Classes = append(data.Classes, Class{ID: intValue(r[0]), Name: stringValue(r[1]), SubjectVariants: variants})
	}

	// 2. 参试学生与考务快照（无学号学生优先使用本次考试考号/考生号作为展示与核算标识）。
	partRows, err := s.db.Query(ctx, `SELECT ep.student_id,
		COALESCE(NULLIF(st.student_no, ''), NULLIF(ep.exam_no, ''), NULLIF(ep.candidate_no, ''), ''),
		st.name,
		COALESCE(ep.class_id, 0), ep.track_snapshot, ep.elective_snapshot,
		ep.foreign_lang_snapshot, ep.status_snapshot, ep.total_score
		FROM exam_participants ep
		JOIN students st ON st.id = ep.student_id
		WHERE ep.exam_cohort_id = ?
		ORDER BY COALESCE(NULLIF(st.student_no, ''), NULLIF(ep.exam_no, ''), ''), ep.id`, ac.ExamCohort.ID)
	if err != nil {
		return BatchData{}, err
	}
	studentIndex := map[int64]int{}
	for _, r := range partRows.Values {
		sid := intValue(r[0])
		tot, _ := nullableFloat(r[8])
		fl := stringValue(r[6])
		studentIndex[sid] = len(data.Students)
		data.Students = append(data.Students, Student{
			ID:             sid,
			StudentNo:      stringValue(r[1]),
			Name:           stringValue(r[2]),
			ClassID:        intValue(r[3]),
			Track:          stringValue(r[4]),
			Elective:       stringValue(r[5]),
			Japanese:       fl == "japanese",
			Status:         stringValue(r[7]),
			TotalScore:     tot,
			Scores:         map[string]float64{},
			ScoreFlags:     map[string]string{},
			TeachingGroups: map[string]int64{},
		})
	}

	// 3. 教学班字典（仅纳入参与量化考核的学科；常规班按 admin_class_id，走班按 admin_class_id 或多数归属行政班推断参考班级，同时统计分班走班在册总人数）。
	tgRows, err := s.db.Query(ctx, `SELECT g.id, g.subject, g.name, g.kind, COALESCE(g.admin_class_id, 0),
		COALESCE((SELECT st.current_class_id FROM teaching_group_students tgs
			JOIN students st ON st.id = tgs.student_id
			WHERE tgs.teaching_group_id = g.id AND st.current_class_id IS NOT NULL
			GROUP BY st.current_class_id ORDER BY COUNT(*) DESC, st.current_class_id LIMIT 1), 0),
		CASE WHEN g.kind = 'walking' THEN (
			SELECT COUNT(*) FROM teaching_group_students tgs
			WHERE tgs.teaching_group_id = g.id AND tgs.ended_at IS NULL
		) ELSE 0 END
		FROM teaching_groups g
		LEFT JOIN subjects subj ON subj."key" = g.subject
		WHERE g.cohort_id = ? AND g.phase = ? AND g.roster_key = ? AND COALESCE(subj.assessed, 1) = 1
		ORDER BY g.subject, g.name`, cohortID, phase, rosterKey)
	if err != nil {
		return BatchData{}, err
	}
	adminGroupByClassSubj := map[string]int64{}
	tgKindByID := map[int64]string{}
	walkingRosterCount := map[int64]int{}
	for _, r := range tgRows.Values {
		gid := intValue(r[0])
		subj := stringValue(r[1])
		name := stringValue(r[2])
		kind := stringValue(r[3])
		cid := intValue(r[4])
		if cid == 0 {
			cid = intValue(r[5])
		}
		tgKindByID[gid] = kind
		if kind == "walking" {
			walkingRosterCount[gid] = int(intValue(r[6]))
		}
		if kind == "admin" && cid > 0 {
			adminGroupByClassSubj[fmt.Sprintf("%d\x00%s", cid, subj)] = gid
		}
		data.TeachingGroups = append(data.TeachingGroups, TeachingGroup{
			ID: gid, Subject: subj, Name: name, ClassID: cid,
		})
	}

	// 先填充学生常规行政教学班，再用显式走班覆盖，最后优先采用 exam_scores.teaching_group_id_snapshot！
	for idx := range data.Students {
		for _, tg := range data.TeachingGroups {
			if gid := adminGroupByClassSubj[fmt.Sprintf("%d\x00%s", data.Students[idx].ClassID, tg.Subject)]; gid > 0 {
				data.Students[idx].TeachingGroups[tg.Subject] = gid
			}
		}
	}
	walkRows, err := s.db.Query(ctx, `SELECT tgs.student_id, tgs.subject, tgs.teaching_group_id
		FROM teaching_group_students tgs
		LEFT JOIN subjects subj ON subj."key" = tgs.subject
		WHERE tgs.cohort_id = ? AND tgs.phase = ? AND tgs.roster_key = ? AND tgs.ended_at IS NULL AND COALESCE(subj.assessed, 1) = 1`, cohortID, phase, rosterKey)
	if err != nil {
		return BatchData{}, err
	}
	for _, r := range walkRows.Values {
		if idx, ok := studentIndex[intValue(r[0])]; ok {
			data.Students[idx].Walking = true
			data.Students[idx].TeachingGroups[stringValue(r[1])] = intValue(r[2])
		}
	}

	// 4. 成绩及考试教学班快照。
	scoreRows, err := s.db.Query(ctx, `SELECT ep.student_id, es.subject, es.score, es.flag, COALESCE(es.teaching_group_id_snapshot, 0)
		FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id
		LEFT JOIN subjects subj ON subj."key" = es.subject
		WHERE ep.exam_cohort_id = ? AND COALESCE(subj.assessed, 1) = 1 ORDER BY ep.student_id, es.subject`, ac.ExamCohort.ID)
	if err != nil {
		return BatchData{}, err
	}
	for _, r := range scoreRows.Values {
		idx, ok := studentIndex[intValue(r[0])]
		if !ok {
			continue
		}
		subj := stringValue(r[1])
		if snapTG := intValue(r[4]); snapTG > 0 {
			data.Students[idx].TeachingGroups[subj] = snapTG
		}
		val, present := nullableFloat(r[2])
		flag := strings.TrimSpace(stringValue(r[3]))
		if flag != "" {
			data.Students[idx].ScoreFlags[subj] = flag
		}
		if present && val != nil {
			data.Students[idx].Scores[subj] = *val
		}
	}

	// 5. 任课关系（按考试所在分期 roster_key 与学期 term 精准匹配：
	//    优先取 ta.term == exam.Term，缺失时依次回退上一学期（如春季回退秋季）与未分学期通用任课 ""）。
	assignRows, err := s.db.Query(ctx, `SELECT ta.teacher_id, t.name, ta.teaching_group_id, ta.term
		FROM teaching_assignments ta
		JOIN teachers t ON t.id = ta.teacher_id
		JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
		LEFT JOIN subjects subj ON subj."key" = tg.subject
		WHERE ta.cohort_id = ? AND ta.phase = ? AND tg.roster_key = ?
		AND (ta.status = 'active' OR ta.end_reason IN ('promoted','split','graduated'))
		AND COALESCE(subj.assessed, 1) = 1
		ORDER BY ta.id`, cohortID, phase, rosterKey)
	if err != nil {
		return BatchData{}, err
	}
	type rawAssign struct {
		teacherID   int64
		teacherName string
		tgID        int64
		term        string
	}
	byGroup := map[int64][]rawAssign{}
	var groupOrder []int64
	for _, r := range assignRows.Values {
		item := rawAssign{
			teacherID:   intValue(r[0]),
			teacherName: stringValue(r[1]),
			tgID:        intValue(r[2]),
			term:        strings.TrimSpace(stringValue(r[3])),
		}
		if _, exists := byGroup[item.tgID]; !exists {
			groupOrder = append(groupOrder, item.tgID)
		}
		byGroup[item.tgID] = append(byGroup[item.tgID], item)
	}
	seenAssign := map[string]bool{}
	for _, tgID := range groupOrder {
		items := byGroup[tgID]
		// 按优先级筛选当前教学班对本场考试生效的学期记录。
		var candidates []rawAssign
		if examTerm != "" {
			for _, it := range items {
				if it.term == examTerm {
					candidates = append(candidates, it)
				}
			}
			if len(candidates) == 0 && examTerm == ExamTermSecond {
				for _, it := range items {
					if it.term == ExamTermFirst {
						candidates = append(candidates, it)
					}
				}
			}
		}
		if len(candidates) == 0 {
			for _, it := range items {
				if it.term == "" {
					candidates = append(candidates, it)
				}
			}
		}
		if len(candidates) == 0 {
			candidates = items
		}
		for _, it := range candidates {
			key := fmt.Sprintf("%d\x00%d", it.teacherID, it.tgID)
			if seenAssign[key] {
				continue
			}
			seenAssign[key] = true
			data.Assignments = append(data.Assignments, Assignment{
				TeacherID:       it.teacherID,
				TeacherName:     it.teacherName,
				TeachingGroupID: it.tgID,
			})
		}
	}

	// 6. 班级目标及微调、剔除。
	targetIndex := map[int64]int{}
	tRows, err := s.db.Query(ctx, `SELECT class_id, tier_key, target_count, actual_count
		FROM assessment_class_targets WHERE assessment_id = ? ORDER BY class_id, tier_key`, assessmentID)
	if err != nil {
		return BatchData{}, err
	}
	for _, r := range tRows.Values {
		cid := intValue(r[0])
		idx, ok := targetIndex[cid]
		if !ok {
			idx = len(data.ClassTargets)
			targetIndex[cid] = idx
			data.ClassTargets = append(data.ClassTargets, ClassTarget{
				ClassID:      cid,
				Counts:       map[string]*float64{},
				ActualCounts: map[string]*float64{},
			})
		}
		tierKey := stringValue(r[1])
		if tv, hasTV := nullableFloat(r[2]); hasTV {
			data.ClassTargets[idx].Counts[tierKey] = tv
		}
		if av, hasAV := nullableFloat(r[3]); hasAV {
			data.ClassTargets[idx].ActualCounts[tierKey] = av
		}
	}

	adjRows, err := s.db.Query(ctx, `SELECT class_id, tier_key, adjusted_target, excluded
		FROM assessment_target_adjustments WHERE assessment_id = ? ORDER BY id`, assessmentID)
	if err != nil {
		return BatchData{}, err
	}
	for _, r := range adjRows.Values {
		cid := intValue(r[0])
		tierKey := stringValue(r[1])
		adjVal, hasAdj := nullableFloat(r[2])
		excluded := intValue(r[3]) != 0
		if excluded {
			data.ExcludedCompletionClasses[cid] = true
		}
		if tierKey != "" && hasAdj && adjVal != nil {
			idx, ok := targetIndex[cid]
			if !ok {
				idx = len(data.ClassTargets)
				targetIndex[cid] = idx
				data.ClassTargets = append(data.ClassTargets, ClassTarget{
					ClassID:      cid,
					Counts:       map[string]*float64{},
					ActualCounts: map[string]*float64{},
				})
			}
			copied := *adjVal
			data.ClassTargets[idx].Counts[tierKey] = &copied
		}
	}

	// 7. 基数（student_entry_scores 聚合 + cohort_walking_merges + cohort_baseline_overrides），
	// 并为每个教学班填充单科目标与入口基数。
	// 走班教学班（kind='walking'）默认使用分班时该科目走班在册总人数作为单科目标，支持 assessment_walking_targets 手动微调覆盖。
	if err := s.fillCohortBaselines(ctx, cohortID, phase, rosterKey, &data); err != nil {
		return BatchData{}, err
	}
	classSingleTargets := make(map[int64]float64, len(data.ClassTargets))
	for _, ct := range data.ClassTargets {
		if v, ok := ct.Counts["single_subject"]; ok && v != nil {
			classSingleTargets[ct.ClassID] = *v
		} else if v, ok := ct.Counts["undergraduate"]; ok && v != nil {
			classSingleTargets[ct.ClassID] = *v
		}
	}
	walkTargetOverrides := map[int64]float64{}
	wtRows, err := s.db.Query(ctx, `SELECT teaching_group_id, target_count FROM assessment_walking_targets WHERE assessment_id = ?`, assessmentID)
	if err != nil {
		return BatchData{}, err
	}
	for _, r := range wtRows.Values {
		walkTargetOverrides[intValue(r[0])] = floatValue(r[1])
	}
	for i := range data.TeachingGroups {
		tg := &data.TeachingGroups[i]
		if tgKindByID[tg.ID] == "walking" {
			if ov, ok := walkTargetOverrides[tg.ID]; ok {
				tg.Target = ov
			} else if rc := walkingRosterCount[tg.ID]; rc > 0 {
				tg.Target = float64(rc)
			} else if tv, ok := classSingleTargets[tg.ClassID]; ok {
				tg.Target = tv
			}
		} else if tv, ok := classSingleTargets[tg.ClassID]; ok {
			tg.Target = tv
		}
		if tg.ClassID > 0 {
			cidStr := strconv.FormatInt(tg.ClassID, 10)
			if sm := data.ClassBaselines[tg.Subject]; sm != nil {
				tg.BaselineAverage = sm[cidStr]
			}
			if rm := data.ClassBaselineRatios[tg.Subject]; rm != nil {
				tg.BaselineRatio = rm[cidStr]
			}
		}
	}

	// 8. 学科线与总分档位线（单科多档位时优先采用本科线 undergraduate；同时保留教材版本 variant）。
	cRows, err := s.db.Query(ctx, `SELECT ec.kind, ec."key", ec.tier_key, ec.track, ec.variant, ec.cutoff FROM exam_cutoffs ec
		LEFT JOIN subjects subj ON ec.kind = 'subject' AND subj."key" = ec."key"
		WHERE ec.exam_cohort_id = ? AND (ec.kind <> 'subject' OR COALESCE(subj.assessed, 1) = 1)
		ORDER BY ec.kind, ec."key", CASE WHEN ec.tier_key = 'undergraduate' THEN 0 ELSE 1 END, ec.tier_key, ec.track, ec.variant`, ac.ExamCohort.ID)
	if err != nil {
		return BatchData{}, err
	}
	seenSubjTrackVar := map[string]bool{}
	for _, r := range cRows.Values {
		kind := stringValue(r[0])
		key := stringValue(r[1])
		tierKey := stringValue(r[2])
		track := stringValue(r[3])
		variant := stringValue(r[4])
		val := floatValue(r[5])
		switch kind {
		case "subject":
			stKey := key + "\x00" + track + "\x00" + variant
			if seenSubjTrackVar[stKey] {
				continue
			}
			seenSubjTrackVar[stKey] = true
			data.SubjectCutoffs = append(data.SubjectCutoffs, SubjectCutoff{Subject: key, TierKey: tierKey, Track: track, Variant: variant, Value: val, Cutoff: val})
		case "tier":
			data.TierCutoffs = append(data.TierCutoffs, TierCutoff{TierKey: key, Track: track, Value: val, Cutoff: val})
		}
	}

	// 9. 本次考核按科微调的分档边界。
	overrides, err := s.ListAssessmentBoundaryOverrides(ctx, assessmentID)
	if err != nil {
		return BatchData{}, err
	}
	data.BoundaryOverrides = overrides
	return data, nil
}

func (s *Store) fillCohortBaselines(ctx context.Context, cohortID int64, phase, rosterKey string, data *BatchData) error {
	summary, err := s.ComputeCohortBaselinesForPeriod(ctx, cohortID, phase, rosterKey)
	if err != nil {
		return err
	}
	for subj, avg := range summary.GradeAverages {
		data.GradeBaselines[subj] = avg
	}
	for _, cls := range summary.Classes {
		cid := strconv.FormatInt(cls.ClassID, 10)
		for subj, metric := range cls.Metrics {
			if metric.ValidCount == 0 && !metric.IsOverridden {
				continue
			}
			if data.ClassBaselines[subj] == nil {
				data.ClassBaselines[subj] = map[string]float64{}
			}
			data.ClassBaselines[subj][cid] = metric.EffectiveAvg
			if metric.EffectiveRatio > 0 {
				if data.ClassBaselineRatios[subj] == nil {
					data.ClassBaselineRatios[subj] = map[string]float64{}
				}
				data.ClassBaselineRatios[subj][cid] = metric.EffectiveRatio
			}
		}
	}
	return nil
}

// resolveCohortClassToPhaseMap 将同一级下各阶段 class_id 沿 continued_from_class_id 链映射到 targetPhase 的 class_id。
func (s *Store) resolveCohortClassToPhaseMap(ctx context.Context, cohortID int64, targetPhase string) (map[int64]int64, error) {
	rows, err := s.db.Query(ctx, `SELECT id, phase, continued_from_class_id FROM classes WHERE cohort_id = ?`, cohortID)
	if err != nil {
		return nil, err
	}
	phaseByID := make(map[int64]string, len(rows.Values))
	nextByID := make(map[int64]int64, len(rows.Values))
	for _, r := range rows.Values {
		id := intValue(r[0])
		phaseByID[id] = stringValue(r[1])
		if prevID, ok := nullableInt64(r[2]); ok && prevID > 0 {
			nextByID[prevID] = id
		}
	}
	resolved := make(map[int64]int64, len(phaseByID))
	for id, ph := range phaseByID {
		if ph == targetPhase {
			resolved[id] = id
			continue
		}
		cur := id
		visited := map[int64]bool{id: true}
		for {
			next, ok := nextByID[cur]
			if !ok || next <= 0 || visited[next] {
				break
			}
			visited[next] = true
			if phaseByID[next] == targetPhase {
				resolved[id] = next
				break
			}
			cur = next
		}
	}
	return resolved, nil
}

// SaveAssessmentRun 保存一次考核的核算运行（包含 result_rows、participants_json、result_row_teachers 与 personal_scores）。
func (s *Store) SaveAssessmentRun(ctx context.Context, assessmentID, versionID int64, inputHash string, inputSummary map[string]string, result calc.Result, official bool) (int64, error) {
	ac, err := s.LoadAssessmentContext(ctx, assessmentID)
	if err != nil {
		return 0, err
	}
	// 仅查询本次涉及的教师 ID（或姓名回退）-> 姓名快照映射。
	teacherIDSet := map[int64]bool{}
	teacherNameFallbackSet := map[string]bool{}
	for _, row := range result.Rows {
		hasID := false
		for _, tidStr := range row.TeacherIDs {
			if tid, pErr := strconv.ParseInt(tidStr, 10, 64); pErr == nil && tid > 0 {
				teacherIDSet[tid] = true
				hasID = true
			}
		}
		if !hasID {
			for _, name := range row.TeacherNames {
				if name = strings.TrimSpace(name); name != "" {
					teacherNameFallbackSet[name] = true
				}
			}
		}
	}
	for _, ps := range result.Personal {
		if tid, pErr := strconv.ParseInt(ps.TeacherID, 10, 64); pErr == nil && tid > 0 {
			teacherIDSet[tid] = true
		}
	}
	teacherNameMap := make(map[int64]string, len(teacherIDSet))
	if len(teacherIDSet) > 0 || len(teacherNameFallbackSet) > 0 {
		var conds []string
		var tArgs []any
		if len(teacherIDSet) > 0 {
			conds = append(conds, "id IN ("+placeholders(len(teacherIDSet))+")")
			for tid := range teacherIDSet {
				tArgs = append(tArgs, tid)
			}
		}
		if len(teacherNameFallbackSet) > 0 {
			conds = append(conds, "name IN ("+placeholders(len(teacherNameFallbackSet))+")")
			for name := range teacherNameFallbackSet {
				tArgs = append(tArgs, name)
			}
		}
		tRows, err := s.db.Query(ctx, `SELECT id, name FROM teachers WHERE `+strings.Join(conds, " OR "), tArgs...)
		if err != nil {
			return 0, err
		}
		for _, r := range tRows.Values {
			teacherNameMap[intValue(r[0])] = stringValue(r[1])
		}
	}

	summaryText := ""
	if len(inputSummary) > 0 {
		raw, err := json.Marshal(inputSummary)
		if err != nil {
			return 0, err
		}
		summaryText = string(raw)
	}
	now := s.now().Format(time.RFC3339Nano)
	var statements []sqlite.Statement
	if official {
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE result_runs SET is_official = 0 WHERE assessment_id = ? AND is_official = 1`,
			Args: []any{assessmentID},
		})
	}
	runStmtIdx := len(statements)
	statements = append(statements, sqlite.Statement{
		SQL: `INSERT INTO result_runs(assessment_id, plan_version_id, input_hash, input_summary_json, is_official, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`,
		Args: []any{assessmentID, versionID, inputHash, summaryText, boolInt(official), now},
	})

	for _, row := range result.Rows {
		groupID, err := strconv.ParseInt(row.TeachingGroupID, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("教学班标识 %q 格式不正确", row.TeachingGroupID)
		}
		var classID any
		if row.ClassID != "" {
			if parsed, err := strconv.ParseInt(row.ClassID, 10, 64); err == nil && parsed > 0 {
				classID = parsed
			}
		}
		indicatorsJSON, err := json.Marshal(row.IndicatorValues)
		if err != nil {
			return 0, err
		}
		partPayload := make([]ResultRowStudent, 0, len(row.Participants))
		for _, p := range row.Participants {
			partPayload = append(partPayload, ResultRowStudent{StudentNo: p.StudentNo, Name: p.Name})
		}
		participantsJSON, err := json.Marshal(partPayload)
		if err != nil {
			return 0, err
		}
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO result_rows(
				run_id, teaching_group_id, teaching_group_name, subject, class_id, class_name,
				class_count, class_average, grade_average, baseline_average, baseline_ratio,
				improvement_raw, improvement_score, pass_count, pass_target, pass_raw, pass_score,
				completion_actual, completion_base, completion_raw, completion_participate, completion_score,
				total_score, rank, tier_index, points, participants_json, indicator_values_json)
				VALUES ((SELECT MAX(id) FROM result_runs WHERE assessment_id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{
				assessmentID, groupID, row.TeachingGroupName, row.Subject, classID, row.ClassName,
				row.ClassCount, row.ClassAverage, row.GradeAverage, row.BaselineAverage, row.BaselineRatio,
				row.ImprovementRaw, row.ImprovementScore, row.PassCount, row.PassTarget, row.PassRaw, row.PassScore,
				row.CompletionActual, row.CompletionBase, row.CompletionRaw, boolInt(row.CompletionParticipating), row.CompletionScore,
				row.Total, row.Rank, row.TierIndex, row.Points, string(participantsJSON), string(indicatorsJSON),
			},
		})
		seenTIDs := map[int64]bool{}
		for _, tidStr := range row.TeacherIDs {
			tid, err := strconv.ParseInt(tidStr, 10, 64)
			if err != nil || tid <= 0 || seenTIDs[tid] {
				continue
			}
			seenTIDs[tid] = true
			tName := teacherNameMap[tid]
			if tName == "" && len(row.TeacherNames) > 0 {
				tName = row.TeacherNames[0]
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO result_row_teachers(result_row_id, teacher_id, teacher_name_snapshot)
					VALUES ((SELECT MAX(id) FROM result_rows WHERE run_id = (SELECT MAX(id) FROM result_runs WHERE assessment_id = ?) AND teaching_group_id = ? AND subject = ?), ?, ?)
					ON CONFLICT(result_row_id, teacher_id) DO NOTHING`,
				Args: []any{assessmentID, groupID, row.Subject, tid, tName},
			})
		}
		if len(seenTIDs) == 0 && len(row.TeacherNames) > 0 {
			for _, name := range row.TeacherNames {
				for tid, tName := range teacherNameMap {
					if tName == name && !seenTIDs[tid] {
						seenTIDs[tid] = true
						statements = append(statements, sqlite.Statement{
							SQL: `INSERT INTO result_row_teachers(result_row_id, teacher_id, teacher_name_snapshot)
								VALUES ((SELECT MAX(id) FROM result_rows WHERE run_id = (SELECT MAX(id) FROM result_runs WHERE assessment_id = ?) AND teaching_group_id = ? AND subject = ?), ?, ?)
								ON CONFLICT(result_row_id, teacher_id) DO NOTHING`,
							Args: []any{assessmentID, groupID, row.Subject, tid, tName},
						})
						break
					}
				}
			}
		}
	}

	for _, ps := range result.Personal {
		tid, err := strconv.ParseInt(ps.TeacherID, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("教师标识 %q 格式不正确", ps.TeacherID)
		}
		gpJSON, err := json.Marshal(ps.GroupPoints)
		if err != nil {
			return 0, err
		}
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO personal_scores(run_id, teacher_id, teacher_name_snapshot, cohort_id, phase_at_exam, subject, group_points_json, score)
				VALUES ((SELECT MAX(id) FROM result_runs WHERE assessment_id = ?), ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{assessmentID, tid, ps.TeacherName, ac.Cohort.ID, ac.Grade, ps.Subject, string(gpJSON), ps.Score},
		})
	}
	for _, b := range result.Boundaries {
		source := b.Source
		if source != "override" {
			source = "default"
		}
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO result_run_boundaries(run_id, subject, group_count, first_rank, second_rank, source, reason)
				VALUES ((SELECT MAX(id) FROM result_runs WHERE assessment_id = ?), ?, ?, ?, ?, ?, ?)
				ON CONFLICT(run_id, subject) DO UPDATE SET
					group_count = excluded.group_count,
					first_rank = excluded.first_rank,
					second_rank = excluded.second_rank,
					source = excluded.source,
					reason = excluded.reason`,
			Args: []any{assessmentID, b.Subject, b.GroupCount, b.First, b.Second, source, b.Reason},
		})
	}
	if official {
		statements = append(statements,
			sqlite.Statement{
				SQL: `UPDATE assessments SET plan_version_id = ?, status = 'calculated',
					current_run_id = (SELECT MAX(id) FROM result_runs WHERE assessment_id = ?), revision = revision + 1 WHERE id = ?`,
				Args: []any{versionID, assessmentID, assessmentID},
			},
			sqlite.Statement{
				SQL:  `UPDATE exams SET status = 'assessed' WHERE id = ? AND status <> 'archived'`,
				Args: []any{ac.Exam.ID},
			},
			bumpRevisionStatement(fmt.Sprintf("assessment:%d", assessmentID), now),
			sqlite.Statement{
				SQL: `INSERT INTO audit_logs(action, target_type, target_id, payload_json, created_at)
					VALUES ('calculate_assessment', 'assessment', ?, json_object('run_id', (SELECT MAX(id) FROM result_runs WHERE assessment_id = ?), 'version_id', ?), ?)`,
				Args: []any{assessmentID, assessmentID, versionID, now},
			},
		)
	}
	results, err := s.db.Transaction(ctx, statements)
	if err != nil {
		return 0, err
	}
	return results[runStmtIdx].LastInsertID, nil
}

// ListAssessmentRuns 返回一次考核的历史核算记录，最新在前。
func (s *Store) ListAssessmentRuns(ctx context.Context, assessmentID int64) ([]AssessmentRunSummary, error) {
	rows, err := s.db.Query(ctx, `SELECT id, plan_version_id, input_hash, is_official, created_at
		FROM result_runs WHERE assessment_id = ? ORDER BY id DESC`, assessmentID)
	if err != nil {
		return nil, err
	}
	out := make([]AssessmentRunSummary, 0, len(rows.Values))
	for _, r := range rows.Values {
		createdAt, err := parseTime(r[4])
		if err != nil {
			return nil, err
		}
		out = append(out, AssessmentRunSummary{
			ID:            intValue(r[0]),
			PlanVersionID: intValue(r[1]),
			InputHash:     stringValue(r[2]),
			IsOfficial:    intValue(r[3]) != 0,
			CreatedAt:     createdAt,
		})
	}
	return out, nil
}

// LatestOfficialAssessmentRun 返回本次考核最新的正式核算结果、明细行与教师个人得分。
func (s *Store) LatestOfficialAssessmentRun(ctx context.Context, assessmentID int64) (ResultRun, []StoredResultRow, []StoredPersonalScore, error) {
	rows, err := s.db.Query(ctx, `SELECT id, assessment_id, plan_version_id, input_hash, input_summary_json, is_official, created_at
		FROM result_runs WHERE assessment_id = ? AND is_official = 1 ORDER BY id DESC LIMIT 1`, assessmentID)
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	if len(rows.Values) == 0 {
		return ResultRun{}, nil, nil, ErrNotFound
	}
	run, err := assessmentRunFromRow(rows.Values[0])
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	boundaries, err := s.assessmentRunBoundaries(ctx, run.ID)
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	run.Boundaries = boundaries
	resRows, personal, err := s.assessmentRunRows(ctx, run.ID)
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	return run, resRows, personal, nil
}

// AssessmentRunDetail 读取指定某次核算运行（含试算）的明细行与教师个人得分。
func (s *Store) AssessmentRunDetail(ctx context.Context, assessmentID, runID int64) (ResultRun, []StoredResultRow, []StoredPersonalScore, error) {
	rows, err := s.db.Query(ctx, `SELECT id, assessment_id, plan_version_id, input_hash, input_summary_json, is_official, created_at
		FROM result_runs WHERE id = ? AND assessment_id = ? LIMIT 1`, runID, assessmentID)
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	if len(rows.Values) == 0 {
		return ResultRun{}, nil, nil, ErrNotFound
	}
	run, err := assessmentRunFromRow(rows.Values[0])
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	boundaries, err := s.assessmentRunBoundaries(ctx, run.ID)
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	run.Boundaries = boundaries
	resRows, personal, err := s.assessmentRunRows(ctx, run.ID)
	if err != nil {
		return ResultRun{}, nil, nil, err
	}
	return run, resRows, personal, nil
}

func (s *Store) assessmentRunBoundaries(ctx context.Context, runID int64) ([]ResultRunBoundary, error) {
	rows, err := s.db.Query(ctx, `SELECT subject, group_count, first_rank, second_rank, source, reason
		FROM result_run_boundaries WHERE run_id = ? ORDER BY subject`, runID)
	if err != nil {
		return nil, err
	}
	out := make([]ResultRunBoundary, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, ResultRunBoundary{
			Subject:    stringValue(r[0]),
			GroupCount: int(intValue(r[1])),
			FirstRank:  int(intValue(r[2])),
			SecondRank: int(intValue(r[3])),
			Source:     stringValue(r[4]),
			Reason:     stringValue(r[5]),
		})
	}
	return out, nil
}

func assessmentRunFromRow(row []any) (ResultRun, error) {
	createdAt, err := parseTime(row[6])
	if err != nil {
		return ResultRun{}, err
	}
	return ResultRun{
		ID:            intValue(row[0]),
		BatchID:       intValue(row[1]),
		PlanVersionID: intValue(row[2]),
		InputHash:     stringValue(row[3]),
		InputSummary:  stringValue(row[4]),
		IsOfficial:    intValue(row[5]) != 0,
		CreatedAt:     createdAt,
	}, nil
}

func (s *Store) assessmentRunRows(ctx context.Context, runID int64) ([]StoredResultRow, []StoredPersonalScore, error) {
	rRows, err := s.db.Query(ctx, `SELECT id, teaching_group_id, teaching_group_name, subject,
		COALESCE(class_id, 0), class_name, class_count, class_average, grade_average,
		baseline_average, baseline_ratio, improvement_raw, improvement_score,
		pass_count, pass_target, pass_raw, pass_score,
		completion_actual, completion_base, completion_raw, completion_participate, completion_score,
		total_score, rank, tier_index, points, participants_json, indicator_values_json
		FROM result_rows WHERE run_id = ? ORDER BY subject, rank, teaching_group_name`, runID)
	if err != nil {
		return nil, nil, err
	}

	// 批量读取关联教师快照，避免 N+1 查询。
	tRows, err := s.db.Query(ctx, `SELECT rrt.result_row_id, rrt.teacher_id, rrt.teacher_name_snapshot
		FROM result_row_teachers rrt
		JOIN result_rows rr ON rr.id = rrt.result_row_id
		WHERE rr.run_id = ? ORDER BY rrt.teacher_name_snapshot`, runID)
	if err != nil {
		return nil, nil, err
	}
	rowTeacherNames := map[int64][]string{}
	rowTeacherIDs := map[int64][]int64{}
	for _, tr := range tRows.Values {
		rrID := intValue(tr[0])
		rowTeacherIDs[rrID] = append(rowTeacherIDs[rrID], intValue(tr[1]))
		rowTeacherNames[rrID] = append(rowTeacherNames[rrID], stringValue(tr[2]))
	}

	resultRows := make([]StoredResultRow, 0, len(rRows.Values))
	for _, r := range rRows.Values {
		rrID := intValue(r[0])
		names := rowTeacherNames[rrID]
		sort.Strings(names)
		tJSON := "[]"
		if len(names) > 0 {
			if encoded, err := json.Marshal(names); err == nil {
				tJSON = string(encoded)
			}
		}
		resultRows = append(resultRows, StoredResultRow{
			ID:                    rrID,
			TeachingGroupID:       intValue(r[1]),
			TeachingGroupName:     stringValue(r[2]),
			Subject:               stringValue(r[3]),
			ClassID:               intValue(r[4]),
			ClassName:             stringValue(r[5]),
			TeacherNames:          tJSON,
			TeacherIDs:            rowTeacherIDs[rrID],
			ClassCount:            int(intValue(r[6])),
			ClassAverage:          floatValue(r[7]),
			GradeAverage:          floatValue(r[8]),
			BaselineAverage:       floatValue(r[9]),
			BaselineRatio:         floatValue(r[10]),
			ImprovementRaw:        floatValue(r[11]),
			ImprovementScore:      floatValue(r[12]),
			PassCount:             int(intValue(r[13])),
			PassTarget:            floatValue(r[14]),
			PassRaw:               floatValue(r[15]),
			PassScore:             floatValue(r[16]),
			CompletionActual:      floatValue(r[17]),
			CompletionBase:        floatValue(r[18]),
			CompletionRaw:         floatValue(r[19]),
			CompletionParticipate: intValue(r[20]) != 0,
			CompletionScore:       floatValue(r[21]),
			Total:                 floatValue(r[22]),
			Rank:                  int(intValue(r[23])),
			TierIndex:             int(intValue(r[24])),
			Points:                floatValue(r[25]),
			ParticipantsJSON:      stringValue(r[26]),
			IndicatorJSON:         stringValue(r[27]),
		})
	}

	pRows, err := s.db.Query(ctx, `SELECT teacher_id, teacher_name_snapshot, cohort_id, phase_at_exam, subject, group_points_json, score
		FROM personal_scores WHERE run_id = ? ORDER BY score DESC, subject, teacher_name_snapshot`, runID)
	if err != nil {
		return nil, nil, err
	}
	personal := make([]StoredPersonalScore, 0, len(pRows.Values))
	for _, r := range pRows.Values {
		personal = append(personal, StoredPersonalScore{
			TeacherID:   intValue(r[0]),
			TeacherName: stringValue(r[1]),
			CohortID:    intValue(r[2]),
			Grade:       stringValue(r[3]),
			Subject:     stringValue(r[4]),
			GroupPoints: stringValue(r[5]),
			Score:       floatValue(r[6]),
		})
	}
	return resultRows, personal, nil
}

// AssessmentRowStudents 读取某条计算结果下参与核算的学生快照，并补充本次考核的成绩、分数线与达线状态。
func (s *Store) AssessmentRowStudents(ctx context.Context, runID, teachingGroupID int64, subject string) ([]ResultRowStudent, error) {
	rows, err := s.db.Query(ctx, `SELECT rr.participants_json, ec.id
		FROM result_rows rr
		JOIN result_runs rrun ON rrun.id = rr.run_id
		JOIN assessments a ON a.id = rrun.assessment_id
		JOIN exam_cohorts ec ON ec.id = a.exam_cohort_id
		WHERE rr.run_id = ? AND rr.teaching_group_id = ? AND rr.subject = ? LIMIT 1`, runID, teachingGroupID, subject)
	if err != nil {
		return nil, err
	}
	if len(rows.Values) == 0 {
		return nil, nil
	}
	var students []ResultRowStudent
	raw := stringValue(rows.Values[0][0])
	if raw == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(raw), &students); err != nil {
		return nil, err
	}
	ecID := intValue(rows.Values[0][1])

	cutRows, err := s.db.Query(ctx, `SELECT track, cutoff FROM exam_cutoffs
		WHERE exam_cohort_id = ? AND kind = 'subject' AND "key" = ?
		ORDER BY CASE WHEN tier_key = 'undergraduate' THEN 0 ELSE 1 END, tier_key`,
		ecID, subject)
	if err != nil {
		return nil, err
	}
	cutoffs := map[string]float64{}
	for _, cr := range cutRows.Values {
		tr := stringValue(cr[0])
		if _, exists := cutoffs[tr]; !exists {
			cutoffs[tr] = floatValue(cr[1])
		}
	}

	scRows, err := s.db.Query(ctx, `SELECT st.student_no, ep.exam_no, ep.candidate_no, st.id, ep.class_name_snapshot, ep.track_snapshot, es.score, es.flag
		FROM exam_participants ep
		JOIN students st ON st.id = ep.student_id
		LEFT JOIN exam_scores es ON es.exam_participant_id = ep.id AND es.subject = ?
		WHERE ep.exam_cohort_id = ?`, subject, ecID)
	if err != nil {
		return nil, err
	}
	type stuSnap struct {
		id        int64
		className string
		track     string
		score     *float64
		flag      string
	}
	snapByKey := map[string]stuSnap{}
	for _, sr := range scRows.Values {
		sc, has := nullableFloat(sr[6])
		if !has {
			sc = nil
		}
		sid := intValue(sr[3])
		snap := stuSnap{
			id:        sid,
			className: stringValue(sr[4]),
			track:     stringValue(sr[5]),
			score:     sc,
			flag:      stringValue(sr[7]),
		}
		if sid > 0 {
			snapByKey[fmt.Sprintf("stu:%d", sid)] = snap
		}
		for _, rawKey := range []string{stringValue(sr[0]), stringValue(sr[1]), stringValue(sr[2])} {
			if k := strings.TrimSpace(rawKey); k != "" {
				snapByKey[k] = snap
			}
		}
	}

	for i := range students {
		students[i].Position = i + 1
		lookupKey := strings.TrimSpace(students[i].StudentNo)
		if snap, ok := snapByKey[lookupKey]; ok {
			students[i].StudentID = snap.id
			students[i].ClassName = snap.className
			students[i].Track = snap.track
			students[i].Score = snap.score
			students[i].Flag = snap.flag
			if cutoff, ok := cutoffs[snap.track]; ok {
				students[i].Cutoff = cutoff
				if snap.score != nil && cutoff > 0 && *snap.score >= cutoff {
					students[i].Passed = true
				}
			}
		}
		if strings.HasPrefix(students[i].StudentNo, "stu:") {
			students[i].StudentNo = ""
		}
	}
	return students, nil
}

// AssessmentTierKeys 返回考核所属年级应展示的全部达线/目标档位键。
func (s *Store) AssessmentTierKeys(ctx context.Context, assessmentID int64) ([]string, error) {
	return s.assessmentTierKeys(ctx, assessmentID)
}

func (s *Store) assessmentTierKeys(ctx context.Context, assessmentID int64) ([]string, error) {
	plan, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		return nil, err
	}
	ac, err := s.LoadAssessmentContext(ctx, assessmentID)
	if err == nil && ac.Assessment.PlanVersion > 0 {
		if ver, vErr := s.GetVersion(ctx, ac.Assessment.PlanVersion); vErr == nil {
			plan = ver
		}
	}
	keys := make([]string, 0, len(plan.Config.Tiers))
	for _, tier := range plan.Config.Tiers {
		if tier.Key != "" {
			keys = append(keys, tier.Key)
		}
	}
	if len(keys) == 0 {
		for _, tier := range assessment.DefaultConfig().Tiers {
			if tier.Key != "" {
				keys = append(keys, tier.Key)
			}
		}
	}
	return keys, nil
}

// ListClassTargets 返回本次考核已经录入的各班各档位目标（按统一班级排序）。
func (s *Store) ListClassTargets(ctx context.Context, assessmentID int64) ([]AssessmentClassTarget, error) {
	rows, err := s.db.Query(ctx, `SELECT act.class_id, COALESCE(c.name, ''), act.tier_key, act.target_count,
		COALESCE(c.track_hint, ''), COALESCE(c.class_type, '')
		FROM assessment_class_targets act
		LEFT JOIN classes c ON c.id = act.class_id
		WHERE act.assessment_id = ? AND act.target_count IS NOT NULL
		ORDER BY c.name, act.class_id, act.tier_key`, assessmentID)
	if err != nil {
		return nil, err
	}
	type targetRow struct {
		item      AssessmentClassTarget
		trackHint string
		classType string
	}
	buf := make([]targetRow, 0, len(rows.Values))
	for _, r := range rows.Values {
		buf = append(buf, targetRow{
			item: AssessmentClassTarget{
				ClassID:   intValue(r[0]),
				ClassName: stringValue(r[1]),
				TierKey:   stringValue(r[2]),
				Target:    floatValue(r[3]),
			},
			trackHint: stringValue(r[4]),
			classType: stringValue(r[5]),
		})
	}
	sort.SliceStable(buf, func(i, j int) bool {
		if cmp := CompareClassOrder(
			buf[i].trackHint, buf[i].classType, buf[i].item.ClassName, buf[i].item.ClassID,
			buf[j].trackHint, buf[j].classType, buf[j].item.ClassName, buf[j].item.ClassID,
		); cmp != 0 {
			return cmp < 0
		}
		return buf[i].item.TierKey < buf[j].item.TierKey
	})
	out := make([]AssessmentClassTarget, 0, len(buf))
	for _, r := range buf {
		out = append(out, r.item)
	}
	return out, nil
}

// ListAssessmentWalkingTargets 返回本次考核所涉及的走班教学班及其默认目标（分班走班在册总人数）与微调覆盖值。
func (s *Store) ListAssessmentWalkingTargets(ctx context.Context, assessmentID int64) ([]AssessmentWalkingTarget, error) {
	ac, err := s.LoadAssessmentContext(ctx, assessmentID)
	if err != nil {
		return nil, err
	}
	phase := phaseForStage(ac.ExamCohort.GradeLevelAtExam)
	rows, err := s.db.Query(ctx, `SELECT g.id, g.name, g.subject, COALESCE(g.admin_class_id, 0),
		COALESCE(c.name, ''),
		(SELECT COUNT(*) FROM teaching_group_students tgs WHERE tgs.teaching_group_id = g.id AND tgs.ended_at IS NULL),
		awt.target_count,
		COALESCE((SELECT GROUP_CONCAT(t.name, '、') FROM teaching_assignments ta
			JOIN teachers t ON t.id = ta.teacher_id
			WHERE ta.teaching_group_id = g.id AND ta.status = 'active'), '')
		FROM teaching_groups g
		LEFT JOIN classes c ON c.id = g.admin_class_id
		LEFT JOIN subjects subj ON subj."key" = g.subject
		LEFT JOIN assessment_walking_targets awt ON awt.assessment_id = ? AND awt.teaching_group_id = g.id
		WHERE g.cohort_id = ? AND g.phase = ? AND g.kind = 'walking' AND COALESCE(subj.assessed, 1) = 1
		ORDER BY g.subject, g.name`, assessmentID, ac.ExamCohort.CohortID, phase)
	if err != nil {
		return nil, err
	}
	out := make([]AssessmentWalkingTarget, 0, len(rows.Values))
	for _, r := range rows.Values {
		rosterCnt := int(intValue(r[5]))
		ov, hasOv := nullableFloat(r[6])
		eff := float64(rosterCnt)
		if hasOv && ov != nil {
			eff = *ov
		}
		out = append(out, AssessmentWalkingTarget{
			TeachingGroupID:   intValue(r[0]),
			TeachingGroupName: stringValue(r[1]),
			Subject:           stringValue(r[2]),
			AdminClassID:      intValue(r[3]),
			AdminClassName:    stringValue(r[4]),
			RosterCount:       rosterCnt,
			OverrideTarget:    ov,
			EffectiveTarget:   eff,
			Teachers:          stringValue(r[7]),
		})
	}
	return out, nil
}

// SetAssessmentWalkingTarget 为走班教学班设置手动覆盖的单科达线目标。
func (s *Store) SetAssessmentWalkingTarget(ctx context.Context, assessmentID, teachingGroupID int64, target float64) error {
	if math.IsNaN(target) || math.IsInf(target, 0) || target < 0 {
		return fmt.Errorf("走班目标人数必须是非负有限数值")
	}
	now := s.now().Format(time.RFC3339Nano)
	if _, err := s.db.Execute(ctx, `INSERT INTO assessment_walking_targets(assessment_id, teaching_group_id, target_count, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(assessment_id, teaching_group_id) DO UPDATE SET
			target_count = excluded.target_count,
			updated_at = excluded.updated_at`,
		assessmentID, teachingGroupID, target, now); err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, 0, assessmentID)
}

// ClearAssessmentWalkingTarget 清除走班单科目标覆盖，恢复为默认的分班走班在册总人数。
func (s *Store) ClearAssessmentWalkingTarget(ctx context.Context, assessmentID, teachingGroupID int64) error {
	if _, err := s.db.Execute(ctx, `DELETE FROM assessment_walking_targets
		WHERE assessment_id = ? AND teaching_group_id = ?`, assessmentID, teachingGroupID); err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, 0, assessmentID)
}

// SetClassTarget 设置或更新单个班级的某个档位目标人数。
func (s *Store) SetClassTarget(ctx context.Context, assessmentID, classID int64, tierKey string, target float64) error {
	tierKey = strings.TrimSpace(tierKey)
	if tierKey == "" {
		return fmt.Errorf("档位键不能为空")
	}
	if math.IsNaN(target) || math.IsInf(target, 0) || target < 0 {
		return fmt.Errorf("目标人数必须是非负有限数值")
	}
	_, err := s.db.Execute(ctx, `INSERT INTO assessment_class_targets(assessment_id, class_id, tier_key, target_count)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET target_count = excluded.target_count`,
		assessmentID, classID, tierKey, target)
	if err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, 0, assessmentID)
}

// AdjustAssessmentTarget 微调一个班在某个档位的考核目标人数。
func (s *Store) AdjustAssessmentTarget(ctx context.Context, assessmentID, classID int64, tierKey string, value float64, reason string) error {
	tierKey = strings.TrimSpace(tierKey)
	if tierKey == "" {
		return fmt.Errorf("档位键不能为空")
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return fmt.Errorf("调整后的目标人数必须是非负有限数值")
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err := s.db.Execute(ctx, `INSERT INTO assessment_target_adjustments(
		assessment_id, class_id, tier_key, adjusted_target, excluded, reason, updated_at)
		VALUES (?, ?, ?, ?, 0, ?, ?)
		ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET
			adjusted_target = excluded.adjusted_target,
			excluded = 0,
			reason = excluded.reason,
			updated_at = excluded.updated_at`,
		assessmentID, classID, tierKey, value, reason, now)
	if err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, 0, assessmentID)
}

// ExcludeAssessmentClass 将某个班级标记为不参与本次考核完成率考核。
func (s *Store) ExcludeAssessmentClass(ctx context.Context, assessmentID, classID int64, reason string) error {
	now := s.now().Format(time.RFC3339Nano)
	_, err := s.db.Execute(ctx, `INSERT INTO assessment_target_adjustments(
		assessment_id, class_id, tier_key, adjusted_target, excluded, reason, updated_at)
		VALUES (?, ?, 'undergraduate', NULL, 1, ?, ?)
		ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET
			excluded = 1,
			reason = excluded.reason,
			updated_at = excluded.updated_at`,
		assessmentID, classID, reason, now)
	if err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, 0, assessmentID)
}

// ApplyZeroTargetBatch 批量处理 0 目标或剔除考核班级的配置项。
func (s *Store) ApplyZeroTargetBatch(ctx context.Context, assessmentID int64, items []ZeroTargetBatchItem, defaultReason string) error {
	now := s.now().Format(time.RFC3339Nano)
	var statements []sqlite.Statement
	for _, item := range items {
		reason := strings.TrimSpace(item.Reason)
		if reason == "" {
			reason = strings.TrimSpace(defaultReason)
		}
		if reason == "" {
			return fmt.Errorf("请说明调整或不参评原因")
		}
		if item.Exclude {
			tierKey := item.TierKey
			if tierKey == "" {
				tierKey = "undergraduate"
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO assessment_target_adjustments(assessment_id, class_id, tier_key, adjusted_target, excluded, reason, updated_at)
					VALUES (?, ?, ?, NULL, 1, ?, ?)
					ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET excluded = 1, reason = excluded.reason, updated_at = excluded.updated_at`,
				Args: []any{assessmentID, item.ClassID, tierKey, reason, now},
			})
			continue
		}
		addTarget := func(tierKey string, val float64) error {
			tierKey = strings.TrimSpace(tierKey)
			if tierKey == "" {
				return fmt.Errorf("档位键不能为空")
			}
			if math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
				return fmt.Errorf("目标人数必须是非负有限数值")
			}
			statements = append(statements,
				sqlite.Statement{
					SQL: `INSERT INTO assessment_class_targets(assessment_id, class_id, tier_key, target_count)
						VALUES (?, ?, ?, ?)
						ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET target_count = excluded.target_count`,
					Args: []any{assessmentID, item.ClassID, tierKey, val},
				},
				sqlite.Statement{
					SQL: `INSERT INTO assessment_target_adjustments(assessment_id, class_id, tier_key, adjusted_target, excluded, reason, updated_at)
						VALUES (?, ?, ?, ?, 0, ?, ?)
						ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET adjusted_target = excluded.adjusted_target, excluded = 0, reason = excluded.reason, updated_at = excluded.updated_at`,
					Args: []any{assessmentID, item.ClassID, tierKey, val, reason, now},
				},
			)
			return nil
		}
		for tier, val := range item.Targets {
			if err := addTarget(tier, val); err != nil {
				return err
			}
		}
		if item.Target != nil {
			tierKey := item.TierKey
			if tierKey == "" {
				tierKey = "undergraduate"
			}
			if err := addTarget(tierKey, *item.Target); err != nil {
				return err
			}
		}
	}
	if len(statements) == 0 {
		return nil
	}
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, 0, assessmentID)
}

// ListAssessmentBoundaryOverrides 返回本次考核已保存的按科分档边界微调列表，按学科排序。
func (s *Store) ListAssessmentBoundaryOverrides(ctx context.Context, assessmentID int64) ([]AssessmentBoundaryOverride, error) {
	rows, err := s.db.Query(ctx, `SELECT id, assessment_id, subject, group_count, first_rank, second_rank, reason, updated_at
		FROM assessment_boundary_overrides WHERE assessment_id = ? ORDER BY subject`, assessmentID)
	if err != nil {
		return nil, err
	}
	out := make([]AssessmentBoundaryOverride, 0, len(rows.Values))
	for _, r := range rows.Values {
		updatedAt, err := parseTime(r[7])
		if err != nil {
			return nil, err
		}
		out = append(out, AssessmentBoundaryOverride{
			ID:           intValue(r[0]),
			AssessmentID: intValue(r[1]),
			Subject:      stringValue(r[2]),
			GroupCount:   int(intValue(r[3])),
			FirstRank:    int(intValue(r[4])),
			SecondRank:   int(intValue(r[5])),
			Reason:       stringValue(r[6]),
			UpdatedAt:    updatedAt,
		})
	}
	return out, nil
}

// SaveAssessmentBoundaryOverrides 在事务内批量保存本次考核的按科分档边界微调，并记录审计日志与数据修订号。
func (s *Store) SaveAssessmentBoundaryOverrides(ctx context.Context, assessmentID int64, items []AssessmentBoundaryOverride) error {
	if err := s.AssertAssessmentCalculable(ctx, assessmentID); err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	now := s.now().Format(time.RFC3339Nano)
	statements := make([]sqlite.Statement, 0, len(items)+3)
	subjects := make([]string, 0, len(items))
	for _, item := range items {
		subj := strings.TrimSpace(item.Subject)
		if subj == "" {
			return fmt.Errorf("分档边界微调的学科不能为空")
		}
		if item.GroupCount <= 0 {
			return fmt.Errorf("学科 %s 的参评教学班数必须大于零", subj)
		}
		if item.FirstRank < 1 || item.SecondRank < item.FirstRank || item.SecondRank > item.GroupCount {
			return fmt.Errorf("学科 %s 的分档边界须满足 1 <= 一档止于 <= 二档止于 <= %d", subj, item.GroupCount)
		}
		subjects = append(subjects, subj)
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO assessment_boundary_overrides(
				assessment_id, subject, group_count, first_rank, second_rank, reason, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(assessment_id, subject) DO UPDATE SET
					group_count = excluded.group_count,
					first_rank = excluded.first_rank,
					second_rank = excluded.second_rank,
					reason = excluded.reason,
					updated_at = excluded.updated_at`,
			Args: []any{assessmentID, subj, item.GroupCount, item.FirstRank, item.SecondRank, strings.TrimSpace(item.Reason), now},
		})
	}
	payload, err := json.Marshal(map[string]any{"subjects": subjects})
	if err != nil {
		return err
	}
	statements = append(statements,
		bumpRevisionStatement(fmt.Sprintf("assessment:%d", assessmentID), now),
		sqlite.Statement{
			SQL: `INSERT INTO audit_logs(action, target_type, target_id, payload_json, created_at)
				VALUES ('save_boundary_overrides', 'assessment', ?, ?, ?)`,
			Args: []any{assessmentID, string(payload), now},
		},
		sqlite.Statement{
			SQL: `UPDATE assessments SET status = 'stale'
				WHERE id = ? AND status = 'calculated'
				AND NOT EXISTS (SELECT 1 FROM archived_assessments WHERE assessment_id = assessments.id)`,
			Args: []any{assessmentID},
		},
	)
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return err
	}
	return nil
}

// ResetAssessmentBoundaryOverride 在事务内删除指定学科的分档边界微调（恢复方案默认），并记录审计日志与数据修订号。
func (s *Store) ResetAssessmentBoundaryOverride(ctx context.Context, assessmentID int64, subject string) error {
	if err := s.AssertAssessmentCalculable(ctx, assessmentID); err != nil {
		return err
	}
	subj := strings.TrimSpace(subject)
	if subj == "" {
		return fmt.Errorf("学科不能为空")
	}
	now := s.now().Format(time.RFC3339Nano)
	payload, err := json.Marshal(map[string]any{"subject": subj})
	if err != nil {
		return err
	}
	statements := []sqlite.Statement{
		{
			SQL:  `DELETE FROM assessment_boundary_overrides WHERE assessment_id = ? AND subject = ?`,
			Args: []any{assessmentID, subj},
		},
		bumpRevisionStatement(fmt.Sprintf("assessment:%d", assessmentID), now),
		{
			SQL: `INSERT INTO audit_logs(action, target_type, target_id, payload_json, created_at)
				VALUES ('reset_boundary_override', 'assessment', ?, ?, ?)`,
			Args: []any{assessmentID, string(payload), now},
		},
		{
			SQL: `UPDATE assessments SET status = 'stale'
				WHERE id = ? AND status = 'calculated'
				AND NOT EXISTS (SELECT 1 FROM archived_assessments WHERE assessment_id = assessments.id)`,
			Args: []any{assessmentID},
		},
	}
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return err
	}
	return nil
}

// ResetAllAssessmentBoundaryOverrides 在事务内清空本次考核的全部按科分档边界微调，并记录审计日志与数据修订号。
func (s *Store) ResetAllAssessmentBoundaryOverrides(ctx context.Context, assessmentID int64) error {
	if err := s.AssertAssessmentCalculable(ctx, assessmentID); err != nil {
		return err
	}
	now := s.now().Format(time.RFC3339Nano)
	statements := []sqlite.Statement{
		{
			SQL:  `DELETE FROM assessment_boundary_overrides WHERE assessment_id = ?`,
			Args: []any{assessmentID},
		},
		bumpRevisionStatement(fmt.Sprintf("assessment:%d", assessmentID), now),
		{
			SQL: `INSERT INTO audit_logs(action, target_type, target_id, payload_json, created_at)
				VALUES ('reset_all_boundary_overrides', 'assessment', ?, '{}', ?)`,
			Args: []any{assessmentID, now},
		},
		{
			SQL: `UPDATE assessments SET status = 'stale'
				WHERE id = ? AND status = 'calculated'
				AND NOT EXISTS (SELECT 1 FROM archived_assessments WHERE assessment_id = assessments.id)`,
			Args: []any{assessmentID},
		},
	}
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return err
	}
	return nil
}

// FindPreviousAssessmentWithTargets 查找同级上一次已经配置过班级分档目标的考核。
func (s *Store) FindPreviousAssessmentWithTargets(ctx context.Context, assessmentID int64) (int64, error) {
	ac, err := s.LoadAssessmentContext(ctx, assessmentID)
	if err != nil {
		return 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT a.id FROM assessments a
		JOIN exam_cohorts ec ON ec.id = a.exam_cohort_id
		JOIN exams e ON e.id = ec.exam_id
		WHERE ec.cohort_id = ? AND a.id <> ?
		AND EXISTS (SELECT 1 FROM assessment_class_targets act WHERE act.assessment_id = a.id)
		ORDER BY CASE WHEN ec.phase_at_exam = ? THEN 0 ELSE 1 END, e.academic_year_start DESC, e.exam_date DESC, a.id DESC LIMIT 1`,
		ac.Cohort.ID, assessmentID, ac.ExamCohort.GradeLevelAtExam)
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 {
		return 0, ErrNotFound
	}
	return intValue(rows.Values[0][0]), nil
}

// CopyAssessmentTargets 从另一次考核复制同一批班级的分档目标。
// 若来源考核与目标考核处于不同阶段（如高二与高三），自动通过班级延续链（continued_from_class_id）或同名班级映射，不写入非目标阶段的班级。
func (s *Store) CopyAssessmentTargets(ctx context.Context, fromAssessmentID, toAssessmentID int64) (int, error) {
	targetRows, err := s.db.Query(ctx, `SELECT ec.cohort_id, ec.phase_at_exam, COALESCE(ec.roster_key, '')
		FROM assessments a
		JOIN exam_cohorts ec ON ec.id = a.exam_cohort_id
		WHERE a.id = ? LIMIT 1`, toAssessmentID)
	if err != nil {
		return 0, err
	}
	if len(targetRows.Values) == 0 {
		return 0, ErrNotFound
	}
	targetCohortID := intValue(targetRows.Values[0][0])
	targetPhase := stringValue(targetRows.Values[0][1])
	if targetPhase == "gaokao" {
		targetPhase = PhaseG3
	}
	targetRosterKey := stringValue(targetRows.Values[0][2])

	clsRows, err := s.db.Query(ctx, `SELECT id, name, COALESCE(continued_from_class_id, 0)
		FROM classes
		WHERE cohort_id = ? AND phase = ? AND roster_key = ?
		ORDER BY CASE WHEN status = 'active' THEN 0 ELSE 1 END, id ASC`,
		targetCohortID, targetPhase, targetRosterKey)
	if err != nil {
		return 0, err
	}
	targetByID := make(map[int64]bool, len(clsRows.Values))
	targetByContinuedFrom := make(map[int64]int64, len(clsRows.Values))
	targetByName := make(map[string]int64, len(clsRows.Values))
	for _, r := range clsRows.Values {
		cid := intValue(r[0])
		cname := stringValue(r[1])
		contID := intValue(r[2])
		targetByID[cid] = true
		if contID > 0 {
			targetByContinuedFrom[contID] = cid
		}
		if key := ClassNameMatchKey(cname); key != "" {
			if _, exists := targetByName[key]; !exists {
				targetByName[key] = cid
			}
		}
	}

	rows, err := s.db.Query(ctx, `SELECT act.class_id, COALESCE(c.name, ''), COALESCE(c.continued_from_class_id, 0), act.tier_key, act.target_count
		FROM assessment_class_targets act
		LEFT JOIN classes c ON c.id = act.class_id
		WHERE act.assessment_id = ?`, fromAssessmentID)
	if err != nil {
		return 0, err
	}
	var statements []sqlite.Statement
	copied := 0
	for _, r := range rows.Values {
		srcClassID := intValue(r[0])
		srcName := stringValue(r[1])
		srcContinuedFrom := intValue(r[2])
		tierKey := stringValue(r[3])
		val, _ := nullableFloat(r[4])

		var destClassID int64
		switch {
		case targetByID[srcClassID]:
			destClassID = srcClassID
		case targetByContinuedFrom[srcClassID] > 0:
			destClassID = targetByContinuedFrom[srcClassID]
		case srcContinuedFrom > 0 && targetByID[srcContinuedFrom]:
			destClassID = srcContinuedFrom
		default:
			if key := ClassNameMatchKey(srcName); key != "" {
				destClassID = targetByName[key]
			}
		}
		if destClassID == 0 {
			continue
		}
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO assessment_class_targets(assessment_id, class_id, tier_key, target_count)
				VALUES (?, ?, ?, ?)
				ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET target_count = excluded.target_count`,
			Args: []any{toAssessmentID, destClassID, tierKey, optionalFloat(val)},
		})
		copied++
	}
	if len(statements) > 0 {
		if _, err := s.db.Transaction(ctx, statements); err != nil {
			return 0, err
		}
	}
	if err := s.markAssessmentStale(ctx, 0, toAssessmentID); err != nil {
		return 0, err
	}
	return copied, nil
}

// ListAssessmentOverview 返回全校所有已创建的考核列表摘要。
func (s *Store) ListAssessmentOverview(ctx context.Context) ([]AssessmentOverview, error) {
	return s.queryAssessmentOverviews(ctx, "", nil)
}

func (s *Store) queryAssessmentOverviews(ctx context.Context, whereSQL string, args []any) ([]AssessmentOverview, error) {
	if whereSQL != "" {
		whereSQL = " WHERE " + whereSQL
	}
	rows, err := s.db.Query(ctx, `SELECT a.id, ec.id, e.id, e.academic_year_start, e.term, e.exam_type,
		e.name, e.exam_date, c.id, c.enrollment_year, ec.phase_at_exam,
		a.status, COALESCE(a.plan_version_id, 0), COALESCE(a.current_run_id, 0),
		(SELECT COUNT(*) FROM exam_scores es JOIN exam_participants ep ON ep.id = es.exam_participant_id WHERE ep.exam_cohort_id = ec.id),
		(SELECT COUNT(*) FROM exam_cutoffs x WHERE x.exam_cohort_id = ec.id AND x.kind = 'subject'),
		(SELECT COUNT(*) FROM exam_cutoffs x WHERE x.exam_cohort_id = ec.id AND x.kind = 'tier'),
		(SELECT COUNT(*) FROM assessment_class_targets t WHERE t.assessment_id = a.id),
		EXISTS(SELECT 1 FROM archived_assessments aa WHERE aa.assessment_id = a.id)
		FROM assessments a
		JOIN exam_cohorts ec ON ec.id = a.exam_cohort_id
		JOIN exams e ON e.id = ec.exam_id
		JOIN cohorts c ON c.id = ec.cohort_id`+whereSQL+`
		ORDER BY e.academic_year_start DESC, e.exam_date DESC, a.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]AssessmentOverview, 0, len(rows.Values))
	for _, r := range rows.Values {
		runID := intValue(r[13])
		out = append(out, AssessmentOverview{
			AssessmentID:      intValue(r[0]),
			ExamCohortID:      intValue(r[1]),
			ExamID:            intValue(r[2]),
			AcademicYearStart: int(intValue(r[3])),
			Term:              stringValue(r[4]),
			ExamType:          stringValue(r[5]),
			ExamName:          stringValue(r[6]),
			ExamDate:          stringValue(r[7]),
			CohortID:          intValue(r[8]),
			CohortName:        formatCohortLabel(int(intValue(r[9]))),
			GradeLevel:        stringValue(r[10]),
			Status:            stringValue(r[11]),
			PlanVersionID:     intValue(r[12]),
			CurrentRunID:      runID,
			HasOfficial:       runID > 0,
			Archived:          intValue(r[18]) != 0,
			ScoreCount:        int(intValue(r[14])),
			SubjectCutoffCnt:  int(intValue(r[15])),
			TierCutoffCnt:     int(intValue(r[16])),
			CutoffCount:       int(intValue(r[15])) + int(intValue(r[16])),
			TargetCount:       int(intValue(r[17])),
		})
	}
	return out, nil
}

// AssessmentRunExists 判断考核是否已有至少一次核算记录。
func (s *Store) AssessmentRunExists(ctx context.Context, assessmentID int64) (bool, error) {
	cnt, err := s.countQuery(ctx, `SELECT COUNT(*) FROM result_runs WHERE assessment_id = ?`, assessmentID)
	return cnt > 0, err
}

// SaveExport 记录考核结果工作簿的导出路径与文件哈希。
func (s *Store) SaveExport(ctx context.Context, runID int64, filePath, fileHash string) error {
	now := s.now().Format(time.RFC3339Nano)
	_, err := s.db.Execute(ctx, `INSERT INTO export_records(run_id, file_path, file_hash, exported_at) VALUES (?, ?, ?, ?)`,
		runID, filePath, fileHash, now)
	return err
}

func (s *Store) markAssessmentStale(ctx context.Context, examCohortID int64, assessmentIDs ...int64) error {
	var targetIDs []int64
	targetIDs = append(targetIDs, assessmentIDs...)
	if examCohortID > 0 {
		if a, err := s.findAssessmentByExamCohort(ctx, examCohortID); err == nil {
			targetIDs = append(targetIDs, a.ID)
		}
	}
	for _, aid := range targetIDs {
		if aid <= 0 {
			continue
		}
		// 归档考核的结果只读，输入数据变化不会让它需要重新计算。
		if _, err := s.db.Execute(ctx, `UPDATE assessments SET status = 'stale'
			WHERE id = ? AND status = 'calculated'
			AND NOT EXISTS (SELECT 1 FROM archived_assessments WHERE assessment_id = assessments.id)`, aid); err != nil {
			return err
		}
	}
	return nil
}

// InputHash 计算方案与考核输入数据的确定性摘要哈希，忽略仅在保存运行后变化的状态和修订号。
func InputHash(plan assessment.Config, data BatchData) (string, error) {
	normalized := data
	normalized.Batch.Status = ""
	normalized.Batch.Revision = 0
	normalized.Batch.CurrentPlanVersionID = 0
	if len(normalized.BoundaryOverrides) > 0 {
		clean := make([]AssessmentBoundaryOverride, len(normalized.BoundaryOverrides))
		for i, o := range normalized.BoundaryOverrides {
			clean[i] = AssessmentBoundaryOverride{
				Subject:    o.Subject,
				GroupCount: o.GroupCount,
				FirstRank:  o.FirstRank,
				SecondRank: o.SecondRank,
				Reason:     o.Reason,
			}
		}
		sort.Slice(clean, func(i, j int) bool { return clean[i].Subject < clean[j].Subject })
		normalized.BoundaryOverrides = clean
	}
	type hashPayload struct {
		Plan assessment.Config
		Data BatchData
	}
	raw, err := json.Marshal(hashPayload{Plan: plan, Data: normalized})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// InputSummary 计算参与核算的十类数据的独立哈希映射，用于向用户精确提示哪一类数据有变动。
func InputSummary(plan assessment.Config, data BatchData) (map[string]string, error) {
	summary := make(map[string]string, len(inputItemOrder)+1)
	hash := func(key string, value any) error {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(encoded)
		summary[key] = hex.EncodeToString(sum[:])
		return nil
	}

	type studentEntry struct {
		ID         int64  `json:"id"`
		StudentNo  string `json:"no"`
		Name       string `json:"name"`
		ClassID    int64  `json:"class"`
		Track      string `json:"track"`
		Status     string `json:"status"`
		Japanese   bool   `json:"jp"`
		TotalScore any    `json:"total"`
		Groups     any    `json:"groups"`
	}
	type scoreEntry struct {
		StudentID int64              `json:"id"`
		Scores    map[string]float64 `json:"scores"`
		Flags     map[string]string  `json:"flags"`
	}
	students := make([]studentEntry, 0, len(data.Students))
	scores := make([]scoreEntry, 0, len(data.Students))
	for _, st := range data.Students {
		students = append(students, studentEntry{
			ID: st.ID, StudentNo: st.StudentNo, Name: st.Name, ClassID: st.ClassID,
			Track: st.Track, Status: st.Status, Japanese: st.Japanese,
			TotalScore: st.TotalScore, Groups: st.TeachingGroups,
		})
		scores = append(scores, scoreEntry{
			StudentID: st.ID, Scores: st.Scores, Flags: st.ScoreFlags,
		})
	}
	excluded := make([]string, 0, len(data.ExcludedCompletionClasses))
	for cid := range data.ExcludedCompletionClasses {
		excluded = append(excluded, strconv.FormatInt(cid, 10))
	}
	sort.Strings(excluded)

	type boundaryEntry struct {
		Subject    string `json:"subject"`
		GroupCount int    `json:"group_count"`
		FirstRank  int    `json:"first_rank"`
		SecondRank int    `json:"second_rank"`
		Reason     string `json:"reason"`
	}
	boundaries := make([]boundaryEntry, 0, len(data.BoundaryOverrides))
	for _, o := range data.BoundaryOverrides {
		boundaries = append(boundaries, boundaryEntry{
			Subject:    o.Subject,
			GroupCount: o.GroupCount,
			FirstRank:  o.FirstRank,
			SecondRank: o.SecondRank,
			Reason:     o.Reason,
		})
	}
	sort.Slice(boundaries, func(i, j int) bool { return boundaries[i].Subject < boundaries[j].Subject })

	items := map[string]any{
		"students": students,
		"scores":   scores,
		"cutoffs": struct {
			Subject []SubjectCutoff `json:"subject"`
			Tier    []TierCutoff    `json:"tier"`
		}{Subject: data.SubjectCutoffs, Tier: data.TierCutoffs},
		"targets": data.ClassTargets,
		"baseline": struct {
			Class map[string]map[string]float64 `json:"class"`
			Ratio map[string]map[string]float64 `json:"ratio"`
			Grade map[string]float64            `json:"grade"`
		}{Class: data.ClassBaselines, Ratio: data.ClassBaselineRatios, Grade: data.GradeBaselines},
		"assignments": data.Assignments,
		"classes":     data.Classes,
		"exclusions":  excluded,
		"boundaries":  boundaries,
	}
	keys := append([]string(nil), inputItemOrder...)
	keys = append(keys, "plan")
	for _, key := range keys {
		val := any(plan)
		if key != "plan" {
			val = items[key]
		}
		if err := hash(key, val); err != nil {
			return nil, err
		}
	}
	return summary, nil
}

// ChangedInputItems 对比已保存的输入摘要和当前输入摘要，返回发生变化的数据项标识。
func ChangedInputItems(storedJSON string, current map[string]string) ([]string, error) {
	stored := map[string]string{}
	if strings.TrimSpace(storedJSON) != "" {
		if err := json.Unmarshal([]byte(storedJSON), &stored); err != nil {
			return nil, err
		}
	} else {
		return nil, nil
	}
	changed := map[string]bool{}
	for key, val := range current {
		if key == "plan" {
			continue
		}
		if stored[key] != val {
			changed[key] = true
		}
	}
	var out []string
	for _, key := range inputItemOrder {
		if changed[key] {
			out = append(out, key)
		}
	}
	return out, nil
}
