package calc

import (
	"fmt"
	"math"
	"sort"

	"tally/internal/assessment"
	"tally/internal/formula"
)

func calculateRow(input Input, group TeachingGroup, classes map[string]AdminClass, targets map[string]ClassTarget, expressions map[string]*formula.Expression, order []string, excluded map[string]bool) (Row, error) {
	count := 0
	sum := 0.0
	passCount := 0
	var participants []Participant
	reference := input.References[group.Subject]
	for _, student := range input.Students {
		if !studentValidForSubject(student, group.Subject, input.Plan.Data) {
			continue
		}
		if !studentInTeachingGroup(student, group) {
			continue
		}
		score := student.Scores[group.Subject]
		count++
		sum += score
		participants = append(participants, Participant{StudentNo: student.ID, Name: student.Name})
		cutoff := reference.Cutoff
		if value, ok := reference.Cutoffs[student.Track]; ok {
			cutoff = value
		}
		if input.Plan.Data.EffectiveSubjectVariantCutoff() == "by_class_variant" {
			if cls, ok := classes[group.AdminClassID]; ok && len(cls.SubjectVariants) > 0 {
				if variant := cls.SubjectVariants[group.Subject]; variant != "" {
					if vMap := reference.VariantCutoffs[student.Track]; vMap != nil {
						if vCut, ok := vMap[variant]; ok && vCut > 0 {
							cutoff = vCut
						}
					}
				}
			}
		}
		if cutoff <= 0 {
			return Row{}, fmt.Errorf("学生 %s 的 %s 类分数线缺失", student.ID, student.Track)
		}
		if score >= cutoff {
			passCount++
		}
	}
	if count == 0 {
		return Row{}, fmt.Errorf("教学班 %s 没有可计算的有效成绩", group.ID)
	}
	classAverage := sum / float64(count)
	baselineRatio := group.BaselineRatio
	if baselineRatio <= 0 {
		baselineRatio = group.BaselineAverage / reference.GradeBaselineAverage
	}

	completionParticipating := !excluded[group.AdminClassID]
	target := ClassTarget{ClassID: group.AdminClassID, Counts: map[string]*float64{}}
	if completionParticipating {
		var ok bool
		target, ok = targets[group.AdminClassID]
		if !ok {
			return Row{}, fmt.Errorf("班级 %s 缺少完成率目标", group.AdminClassID)
		}
	}
	actualCounts := input.ActualTierCounts[group.AdminClassID]
	actual := 0.0
	base := 0.0
	tierActualValues := map[string]formula.Value{}
	tierTargetValues := map[string]formula.Value{}
	if completionParticipating {
		var err error
		actual, base, tierActualValues, tierTargetValues, err = weightedTiers(input.Plan.Tiers, target, actualCounts)
		if err != nil {
			return Row{}, err
		}
		if base == 0 {
			return Row{}, fmt.Errorf("班级 %s 的目标基础分为零", group.AdminClassID)
		}
	} else {
		for _, tier := range input.Plan.Tiers {
			tierActualValues[tier.Key] = formula.Number(actualCounts[tier.Key])
			tierTargetValues[tier.Key] = formula.Number(0)
		}
	}
	targetCompletion := 0.0
	undergraduatePass := 0.0
	if completionParticipating {
		targetCompletion = actual / base
		undergraduatePass = undergraduatePassRatio(input.Plan.Tiers, target, actualCounts)
	}

	env := formula.Env{
		"subject": formula.String(group.Subject),
		"class": formula.Object(map[string]formula.Value{
			"average": formula.Object(map[string]formula.Value{
				group.Subject: formula.Number(classAverage),
			}),
			"count": formula.Object(map[string]formula.Value{
				group.Subject: formula.Number(float64(count)),
			}),
			"passCount": formula.Object(map[string]formula.Value{
				group.Subject: formula.Number(float64(passCount)),
			}),
			"target": formula.Object(map[string]formula.Value{
				group.Subject: formula.Number(group.Target),
			}),
		}),
		"grade": formula.Object(map[string]formula.Value{
			"average": formula.Object(map[string]formula.Value{
				group.Subject: formula.Number(reference.GradeAverage),
			}),
		}),
		"baseline": formula.Object(map[string]formula.Value{
			"average": formula.Object(map[string]formula.Value{
				group.Subject: formula.Number(group.BaselineAverage),
			}),
			"ratio": formula.Object(map[string]formula.Value{
				group.Subject: formula.Number(baselineRatio),
			}),
		}),
		"tier": formula.Object(map[string]formula.Value{
			"actual": formula.Number(actual),
			"base":   formula.Number(base),
			"count":  formula.Object(tierActualValues),
			"target": formula.Object(tierTargetValues),
		}),
		"program": formula.Object(map[string]formula.Value{
			"targetCompletion":  formula.Number(targetCompletion),
			"undergraduatePass": formula.Number(undergraduatePass),
		}),
	}

	points := indicatorPoints(input)
	caps := indicatorCaps(input)
	values := map[string]float64{}
	rawValues := map[string]float64{}
	for _, key := range order {
		if key == "completion" && !completionParticipating {
			values[key] = 0
			rawValues[key] = 0
			continue
		}
		env["indicator"] = formula.Object(numberObject(values))
		value, err := expressions[key].Eval(env)
		if err != nil {
			if key == "pass" && group.Target == 0 {
				values[key] = 0
				rawValues[key] = 0
				continue
			}
			return Row{}, fmt.Errorf("教学班 %s 的指标 %s 计算失败: %w", group.ID, key, err)
		}
		number, ok := value.Number()
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			return Row{}, fmt.Errorf("教学班 %s 的指标 %s 返回值不是有限数值", group.ID, key)
		}
		rawValues[key] = number * points[key]
		values[key] = applyCap(rawValues[key], caps[key])
	}

	row := Row{
		TeachingGroupID:         group.ID,
		TeachingGroupName:       group.Name,
		Subject:                 group.Subject,
		ClassID:                 group.AdminClassID,
		ClassName:               classes[group.AdminClassID].Name,
		ClassAverage:            classAverage,
		ClassCount:              count,
		GradeAverage:            reference.GradeAverage,
		BaselineAverage:         group.BaselineAverage,
		BaselineRatio:           baselineRatio,
		ImprovementRaw:          rawValues["improvement"],
		ImprovementScore:        values["improvement"],
		PassCount:               passCount,
		PassTarget:              group.Target,
		PassRaw:                 rawValues["pass"],
		PassScore:               values["pass"],
		CompletionActual:        actual,
		CompletionBase:          base,
		CompletionRaw:           rawValues["completion"],
		CompletionScore:         values["completion"],
		CompletionParticipating: completionParticipating,
		Participants:            participants,
		IndicatorValues:         values,
	}
	if !completionParticipating {
		row.CompletionScore = 0
		row.IndicatorValues["completion"] = 0
	}
	row.TeacherIDs, row.TeacherNames = teacherRefs(input.Assignments, group.ID)
	row.Total = row.ImprovementScore + row.PassScore
	if row.CompletionParticipating {
		row.Total += row.CompletionScore
	}
	return row, nil
}

func isExcludedFlag(flag string, excludeFlags []string) bool {
	if flag == "" {
		return false
	}
	for _, excluded := range excludeFlags {
		if flag == excluded {
			return true
		}
	}
	return false
}

func studentValid(student Student, data assessment.DataConfig) bool {
	for _, status := range data.ExcludeStatus {
		if student.Status == status {
			return false
		}
	}
	for _, flag := range student.Flags {
		if isExcludedFlag(flag, data.ExcludeFlags) {
			return false
		}
	}
	if data.EffectiveAbsentScope() == "exam" {
		for _, flag := range student.SubjectFlags {
			if isExcludedFlag(flag, data.ExcludeFlags) {
				return false
			}
		}
		for _, score := range student.Scores {
			if score <= 0 {
				return false
			}
		}
	}
	hasPositive := false
	for subj, score := range student.Scores {
		if score > 0 && !isExcludedFlag(student.SubjectFlags[subj], data.ExcludeFlags) {
			hasPositive = true
			break
		}
	}
	return hasPositive
}

func studentValidForSubject(student Student, subject string, data assessment.DataConfig) bool {
	if !studentValid(student, data) {
		return false
	}
	if subject == "english" && student.Japanese && data.Walking.Japanese.EnglishStatistics == "exclude" {
		return false
	}
	if isExcludedFlag(student.SubjectFlags[subject], data.ExcludeFlags) {
		return false
	}
	score, ok := student.Scores[subject]
	return ok && score > 0
}

// IsValidStudent 判断一名学生是否进入本批次的有效考生集合。
func IsValidStudent(student Student, data assessment.DataConfig) bool {
	return studentValid(student, data)
}

// IsValidStudentForSubject 判断一名学生是否进入指定学科的有效实考集合。
func IsValidStudentForSubject(student Student, subject string, data assessment.DataConfig) bool {
	return studentValidForSubject(student, subject, data)
}

func studentInTeachingGroup(student Student, group TeachingGroup) bool {
	if groupID, ok := student.TeachingGroups[group.Subject]; ok && groupID != "" {
		return groupID == group.ID
	}
	return student.AdminClassID == group.AdminClassID
}

func weightedTiers(tiers []assessment.TierConfig, target ClassTarget, actualCounts map[string]float64) (float64, float64, map[string]formula.Value, map[string]formula.Value, error) {
	actualValues := make(map[string]formula.Value, len(tiers))
	targetValues := make(map[string]formula.Value, len(tiers))
	actual := 0.0
	base := 0.0
	for _, tier := range tiers {
		actualCount := actualCounts[tier.Key]
		var count float64
		if targetCount, ok := target.Counts[tier.Key]; ok && targetCount != nil {
			count = *targetCount
		}
		actual += actualCount * tier.Weight
		base += count * tier.Weight
		actualValues[tier.Key] = formula.Number(actualCount)
		targetValues[tier.Key] = formula.Number(count)
	}
	return actual, base, actualValues, targetValues, nil
}

func undergraduatePassRatio(tiers []assessment.TierConfig, target ClassTarget, actualCounts map[string]float64) float64 {
	totalTarget := 0.0
	totalActual := 0.0
	for _, tier := range tiers {
		if t, ok := target.Counts[tier.Key]; ok && t != nil {
			totalTarget += *t
		}
		if a, ok := actualCounts[tier.Key]; ok {
			totalActual += a
		}
	}
	if totalTarget == 0 {
		return 0
	}
	return totalActual / totalTarget
}

func numberObject(values map[string]float64) map[string]formula.Value {
	result := make(map[string]formula.Value, len(values))
	for key, value := range values {
		result[key] = formula.Number(value)
	}
	return result
}

func teacherRefs(assignments []Assignment, teachingGroupID string) ([]string, []string) {
	seenIDs := map[string]bool{}
	seenNames := map[string]bool{}
	var ids, names []string
	for _, assignment := range assignments {
		if assignment.TeachingGroupID != teachingGroupID {
			continue
		}
		if assignment.TeacherID != "" && !seenIDs[assignment.TeacherID] {
			seenIDs[assignment.TeacherID] = true
			ids = append(ids, assignment.TeacherID)
		}
		if assignment.TeacherName != "" && !seenNames[assignment.TeacherName] {
			seenNames[assignment.TeacherName] = true
			names = append(names, assignment.TeacherName)
		}
	}
	sort.Strings(ids)
	sort.Strings(names)
	return ids, names
}
