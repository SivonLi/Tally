package store

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"

	"tally/internal/assessment"
)

// DefaultTargetGenRule 返回学校常用的按中考总分排位自动生成六档目标任务的默认规则：
// 清北默认 0（可按需调整为前 N 名）、C9 顺延 2%、985 顺延 3%、211 顺延 7%、特控累计前 27%、本科累计前 70%，
// 各档互斥不重复计分，同分并列归入较高档。
func DefaultTargetGenRule() TargetGenRule {
	return TargetGenRule{
		IncludeTies: true,
		Tiers: []TargetGenTierRule{
			{TierKey: "qingbei", Mode: "count", Value: 0},
			{TierKey: "c9", Mode: "incremental_ratio", Value: 0.02},
			{TierKey: "project985", Mode: "incremental_ratio", Value: 0.03},
			{TierKey: "project211", Mode: "incremental_ratio", Value: 0.07},
			{TierKey: "special_control", Mode: "cumulative_ratio", Value: 0.27},
			{TierKey: "undergraduate", Mode: "cumulative_ratio", Value: 0.70},
		},
	}
}

// PreviewGeneratedTargets 根据本场考核对应阶段分期的学生中考总分与配置规则，只读预览各行政班自动生成的六档目标与单科目标任务。
func (s *Store) PreviewGeneratedTargets(ctx context.Context, assessmentID int64, rule TargetGenRule) ([]GeneratedClassTarget, error) {
	ac, err := s.LoadAssessmentContext(ctx, assessmentID)
	if err != nil {
		return nil, err
	}
	if len(rule.Tiers) == 0 {
		rule = DefaultTargetGenRule()
	}
	planCfg := assessment.DefaultConfig()
	if ac.Assessment.PlanVersion > 0 {
		if ver, vErr := s.GetVersion(ctx, ac.Assessment.PlanVersion); vErr == nil {
			planCfg = ver.Config
		}
	}
	tierWeights := make(map[string]float64, len(planCfg.Tiers))
	for _, t := range planCfg.Tiers {
		tierWeights[t.Key] = t.Weight
	}

	phase := phaseForStage(ac.ExamCohort.GradeLevelAtExam)
	rosterKey := ac.ExamCohort.RosterKey
	classes, err := s.ListClassesForPeriod(ctx, ac.Cohort.ID, phase, rosterKey)
	if err != nil {
		return nil, err
	}
	if len(classes) == 0 {
		return nil, nil
	}
	classByID := make(map[int64]SchoolClass, len(classes))
	out := make([]GeneratedClassTarget, 0, len(classes))
	outIdx := make(map[int64]int, len(classes))
	for _, cls := range classes {
		classByID[cls.ID] = cls
		outIdx[cls.ID] = len(out)
		counts := make(map[string]float64, len(planCfg.Tiers)+len(rule.Tiers))
		for _, pt := range planCfg.Tiers {
			counts[pt.Key] = 0
		}
		for _, tr := range rule.Tiers {
			counts[tr.TierKey] = 0
		}
		out = append(out, GeneratedClassTarget{
			ClassID:   cls.ID,
			ClassName: cls.Name,
			ClassType: cls.ClassType,
			Counts:    counts,
		})
	}

	hasValidEntryScore := func(values [][]any) bool {
		for _, r := range values {
			if _, ok := outIdx[intValue(r[1])]; !ok {
				continue
			}
			if tot, hasTot := nullableFloat(r[2]); hasTot && tot != nil && *tot > 0 {
				return true
			}
		}
		return false
	}

	// 优先读取该阶段分期的 student_period_memberships；若缺少有效中考总分，
	// 依次回退 students.current_class_id 与本场考试 exam_participants 快照（历史补录场景）。
	stuRows, err := s.db.Query(ctx, `SELECT st.id, COALESCE(spm.class_id, 0), st.entry_total_score
		FROM student_period_memberships spm
		JOIN students st ON st.id = spm.student_id
		JOIN classes c ON c.id = spm.class_id
		WHERE spm.cohort_id = ? AND spm.phase = ? AND spm.roster_key = ?
		AND c.phase = ? AND c.roster_key = ?
		AND spm.status IN ('active','graduated')
		ORDER BY st.id`, ac.Cohort.ID, phase, rosterKey, phase, rosterKey)
	if err != nil {
		return nil, err
	}
	if !hasValidEntryScore(stuRows.Values) {
		curRows, curErr := s.db.Query(ctx, `SELECT st.id, COALESCE(st.current_class_id, 0), st.entry_total_score
			FROM students st
			JOIN classes c ON c.id = st.current_class_id
			WHERE st.cohort_id = ? AND c.phase = ? AND c.roster_key = ?
			AND st.status IN ('active','graduated')
			ORDER BY st.id`, ac.Cohort.ID, phase, rosterKey)
		if curErr != nil {
			return nil, curErr
		}
		if hasValidEntryScore(curRows.Values) || len(stuRows.Values) == 0 {
			stuRows = curRows
		}
	}
	if !hasValidEntryScore(stuRows.Values) {
		epRows, epErr := s.db.Query(ctx, `SELECT st.id, COALESCE(ep.class_id, 0), st.entry_total_score
			FROM exam_participants ep
			JOIN students st ON st.id = ep.student_id
			JOIN classes c ON c.id = ep.class_id
			WHERE ep.exam_cohort_id = ? AND c.phase = ? AND c.roster_key = ?
			AND ep.status_snapshot IN ('active','graduated')
			ORDER BY st.id`, ac.ExamCohort.ID, phase, rosterKey)
		if epErr != nil {
			return nil, epErr
		}
		if hasValidEntryScore(epRows.Values) || len(stuRows.Values) == 0 {
			stuRows = epRows
		}
	}

	type scoredStu struct {
		studentID int64
		classID   int64
		score     float64
	}
	var valid []scoredStu
	for _, r := range stuRows.Values {
		cid := intValue(r[1])
		idx, ok := outIdx[cid]
		if !ok {
			continue
		}
		out[idx].StudentCount++
		tot, hasTot := nullableFloat(r[2])
		if hasTot && tot != nil && *tot > 0 {
			out[idx].ValidEntryCount++
			valid = append(valid, scoredStu{
				studentID: intValue(r[0]),
				classID:   cid,
				score:     *tot,
			})
		}
	}
	if len(valid) == 0 {
		return out, nil
	}

	sort.SliceStable(valid, func(i, j int) bool {
		if valid[i].score != valid[j].score {
			return valid[i].score > valid[j].score
		}
		return valid[i].studentID < valid[j].studentID
	})

	totalN := len(valid)
	cursor := 0
	for _, tr := range rule.Tiers {
		if cursor >= totalN {
			break
		}
		var endIdx int
		switch strings.TrimSpace(tr.Mode) {
		case "count":
			n := int(math.Round(tr.Value))
			if n <= 0 {
				continue
			}
			endIdx = cursor + n
		case "incremental_ratio":
			if tr.Value <= 0 {
				continue
			}
			n := int(math.Floor(float64(totalN)*tr.Value + 1e-9))
			if n <= 0 {
				continue
			}
			endIdx = cursor + n
		case "cumulative_ratio":
			if tr.Value <= 0 {
				continue
			}
			targetEnd := int(math.Floor(float64(totalN)*tr.Value + 1e-9))
			if targetEnd <= cursor {
				continue
			}
			endIdx = targetEnd
		default:
			continue
		}
		if endIdx > totalN {
			endIdx = totalN
		}
		if rule.IncludeTies && endIdx > cursor && endIdx < totalN {
			cutoffScore := valid[endIdx-1].score
			for endIdx < totalN && math.Abs(valid[endIdx].score-cutoffScore) < 1e-9 {
				endIdx++
			}
		}
		for i := cursor; i < endIdx; i++ {
			idx := outIdx[valid[i].classID]
			out[idx].Counts[tr.TierKey]++
		}
		cursor = endIdx
	}

	for i := range out {
		single := 0.0
		weighted := 0.0
		for _, tr := range rule.Tiers {
			cnt := out[i].Counts[tr.TierKey]
			single += cnt
			weighted += cnt * tierWeights[tr.TierKey]
		}
		out[i].SingleSubject = single
		out[i].WeightedBase = weighted
	}
	return out, nil
}

// ApplyGeneratedTargets 将按中考成绩自动生成的六档目标与单科目标任务原子写入 assessment_class_targets，
// 并标记考核为待重算（后续仍可通过导入 Excel 覆盖或手工调整）。
func (s *Store) ApplyGeneratedTargets(ctx context.Context, assessmentID int64, rule TargetGenRule) ([]GeneratedClassTarget, error) {
	if err := s.AssertAssessmentCalculable(ctx, assessmentID); err != nil {
		return nil, err
	}
	generated, err := s.PreviewGeneratedTargets(ctx, assessmentID, rule)
	if err != nil {
		return nil, err
	}
	if len(generated) == 0 {
		return nil, fmt.Errorf("当前阶段分期没有可用于生成目标任务的行政班")
	}
	hasValid := false
	for _, item := range generated {
		if item.ValidEntryCount > 0 {
			hasValid = true
			break
		}
	}
	if !hasValid {
		return nil, fmt.Errorf("当前阶段分期缺少有效的中考入学总分，无法自动生成目标任务")
	}

	now := s.now().Format(time.RFC3339Nano)
	var stmts []sqlite.Statement
	for _, item := range generated {
		for tierKey, cnt := range item.Counts {
			stmts = append(stmts, sqlite.Statement{
				SQL: `INSERT INTO assessment_class_targets(assessment_id, class_id, tier_key, target_count)
					VALUES (?, ?, ?, ?)
					ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET target_count = excluded.target_count`,
				Args: []any{assessmentID, item.ClassID, tierKey, cnt},
			})
		}
		stmts = append(stmts, sqlite.Statement{
			SQL: `INSERT INTO assessment_class_targets(assessment_id, class_id, tier_key, target_count)
				VALUES (?, ?, 'single_subject', ?)
				ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET target_count = excluded.target_count`,
			Args: []any{assessmentID, item.ClassID, item.SingleSubject},
		})
	}
	stmts = append(stmts,
		bumpRevisionStatement(fmt.Sprintf("assessment:%d", assessmentID), now),
		auditLogStatement("generate_assessment_targets", "assessment", assessmentID, map[string]any{
			"classes": len(generated),
		}, now),
	)
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return nil, err
	}
	if err := s.markAssessmentStale(ctx, 0, assessmentID); err != nil {
		return nil, err
	}
	return generated, nil
}
