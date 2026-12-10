package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"weak"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/assessment"
	"tally/internal/store"
	"tally/locales"
)

type planRuntimeState struct {
	baselineVersionID int64
	baselinePlanID    string
	baselineJSON      string
	nextSeq           uint64
	overrideKeys      []uint64
	manualKeys        []uint64
	programKeys       []uint64
	saveAsName        string
}

var (
	planStatesMu sync.Mutex
	planStates   = map[weak.Pointer[app]]*planRuntimeState{}
)

func (a *app) planRuntime() *planRuntimeState {
	wp := weak.Make(a)
	planStatesMu.Lock()
	defer planStatesMu.Unlock()
	st, ok := planStates[wp]
	if !ok {
		st = &planRuntimeState{}
		planStates[wp] = st
		runtime.AddCleanup(a, func(key weak.Pointer[app]) {
			planStatesMu.Lock()
			delete(planStates, key)
			planStatesMu.Unlock()
		}, wp)
	}
	return st
}

func (st *planRuntimeState) syncKeys(keys []uint64, n int) []uint64 {
	if len(keys) > n {
		return keys[:n]
	}
	for len(keys) < n {
		st.nextSeq++
		keys = append(keys, st.nextSeq)
	}
	return keys
}

func removeKeyAt(keys []uint64, idx int) []uint64 {
	if idx < 0 || idx >= len(keys) {
		return keys
	}
	return append(keys[:idx], keys[idx+1:]...)
}

type planSaveChoice int

const (
	planSaveNone planSaveChoice = iota
	planSaveAsking
	planSaveUpdate
	planSaveNew
	planSaveCancel
)

type planOption struct {
	code  string
	label string
}

// 选项文字随视图重建读取，语言切换后立即生效。
func planGradeChoices() []planOption {
	return []planOption{
		{"g1", locales.GradeG1()},
		{"g2", locales.GradeG2()},
		{"g3", locales.GradeG3()},
	}
}

func planExamTypeChoices() []planOption {
	return []planOption{
		{"midterm", locales.ExamMidterm()},
		{"final", locales.ExamFinal()},
		{"gaokao", locales.ExamGaokao()},
	}
}

func planSubjectChoices() []planOption {
	return []planOption{
		{"chinese", locales.SubjectChinese()},
		{"math", locales.SubjectMath()},
		{"english", locales.SubjectEnglish()},
		{"physics", locales.SubjectPhysics()},
		{"chemistry", locales.SubjectChemistry()},
		{"biology", locales.SubjectBiology()},
		{"history", locales.SubjectHistory()},
		{"geography", locales.SubjectGeography()},
		{"politics", locales.SubjectPolitics()},
		{"japanese", locales.SubjectJapanese()},
	}
}

func planIndicatorLabel(key string) string {
	switch key {
	case "improvement":
		return locales.PlanIndicatorImprovement()
	case "pass":
		return locales.PlanIndicatorPass()
	case "completion":
		return locales.PlanIndicatorCompletion()
	}
	return key
}

// planFormulaShapeOther 是公式形状下拉里的自定义形状代码。
const planFormulaShapeOther = "other"

// planFormulaShapeLabel 是公式形状在下拉与预览里的文字。
func (a *app) planFormulaShapeLabel(key, code string) string {
	switch key + "." + code {
	case "improvement.class_grade_baseline":
		return locales.PlanFormulaClassGradeBaseline()
	case "improvement.class_grade":
		return locales.PlanFormulaClassGrade()
	case "improvement.class_baseline":
		return locales.PlanFormulaClassBaseline()
	case "pass.pass_target":
		return locales.PlanFormulaPassTarget()
	case "pass.pass_members":
		return locales.PlanFormulaPassMembers()
	case "completion.tier_weighted":
		return locales.PlanFormulaTierWeighted()
	}
	return code
}

// planFormulaShapeField 是指标公式的选项表单：
// 下拉选择公式形状，公式文本由形状生成；
// 自定义表达式只读回显，重选形状后覆盖。
func (a *app) planFormulaShapeField(p uiPalette, key string, formula *string) {
	t := p.theme
	shapes := assessment.IndicatorFormulaShapes(key)
	code := assessment.FormulaShapeFor(key, *formula)
	options := make([]planOption, 0, len(shapes)+1)
	for _, shape := range shapes {
		options = append(options, planOption{code: shape.Code, label: a.planFormulaShapeLabel(key, shape.Code)})
	}
	if code == "" {
		options = append(options, planOption{code: planFormulaShapeOther, label: locales.PlanFormulaCustom()})
		code = planFormulaShapeOther
	}
	a.codeSelect(&code, options, locales.PlanFormulaLabel(), func(value string) {
		if value == planFormulaShapeOther {
			return
		}
		if text := assessment.FormulaForShape(key, value); text != "" {
			*formula = text
			a.bump()
		}
	})
	if code == planFormulaShapeOther {
		ui.Text(*formula).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(*formula)
	}
}

// planPage 是方案页：顶部的配置切换，下面是全部可编辑的配置项，末尾保存操作栏。
func (a *app) planPage(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.PlanLibraryTitle(), "", nil)
		if len(a.plans) == 0 {
			emptyState(p, iconEmptyPlan, locales.PlanEmpty(), locales.PlanEmptyHint(), nil)
			return
		}
		if version := a.selectedVersion(); version == nil {
			a.planConfigVersionID = 0
		} else if a.planConfigVersionID != version.ID || a.planConfigBaseline != a.selectedPlanID {
			a.loadPlanConfig()
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
			a.planConfigBar(p)
			if a.planError != "" {
				notice(p, noticeWarning, a.planError)
			}
			// 负边距抵消滚动条占位，右侧多留 4px 防止窄屏时卡片贴近滚动条。
			ui.ScrollView().Key("plan-config").Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Margin(0, -t.Space(2)), s.Padding(0, t.Space(3), 0, t.Space(2))).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.Gap(t.Space(5)), s.Padding(0, 0, t.Space(6), 0)).Children(func() {
					a.planFieldSeq = 0
					a.planBasicsSection(p)
					a.planScopeSection(p)
					a.planDataSection(p)
					a.planWalkingSection(p)
					a.planIndicatorsSection(p)
					a.planTiersSection(p)
					a.planRankingSection(p)
					a.planPersonalSection(p)
					a.planProgramsSection(p)
					a.planValidationSection(p)
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(t.Space(2))).Children(func() {
				rule()
				a.planSaveBar(p)
			})
		})
	})
}

// clonePlanConfig 深拷贝方案配置，避免编辑切片、指针或映射字段时原地改写版本快照。
func clonePlanConfig(src assessment.Config) assessment.Config {
	data, err := json.Marshal(src)
	if err != nil {
		return src
	}
	var dst assessment.Config
	if err := json.Unmarshal(data, &dst); err != nil {
		return src
	}
	return dst
}

// loadPlanConfig 把当前方案的版本读入可编辑配置。
func (a *app) loadPlanConfig() {
	version := a.selectedVersion()
	st := a.planRuntime()
	if version == nil {
		a.planConfigVersionID = 0
		st.baselineVersionID = 0
		st.baselinePlanID = ""
		st.baselineJSON = ""
		return
	}
	a.planConfig = clonePlanConfig(version.Config)
	a.planConfigVersionID = version.ID
	a.planConfigBaseline = a.selectedPlanID
	if saved, err := json.Marshal(version.Config); err == nil {
		st.baselineVersionID = version.ID
		st.baselinePlanID = a.selectedPlanID
		st.baselineJSON = string(saved)
	} else {
		st.baselineVersionID = 0
		st.baselinePlanID = ""
		st.baselineJSON = ""
	}
	st.overrideKeys = nil
	st.manualKeys = nil
	st.programKeys = nil
}

// planConfigDirty 判断当前考核方案编辑区是否存在未保存的改动。
func (a *app) planConfigDirty() bool {
	if a.normalizedPage() != pagePlans || a.planConfigVersionID == 0 {
		return false
	}
	version := a.selectedVersion()
	if version == nil || version.ID != a.planConfigVersionID {
		return false
	}
	st := a.planRuntime()
	if st.baselineVersionID != version.ID || st.baselinePlanID != a.selectedPlanID || st.baselineJSON == "" {
		saved, err := json.Marshal(version.Config)
		if err != nil {
			return false
		}
		st.baselineVersionID = version.ID
		st.baselinePlanID = a.selectedPlanID
		st.baselineJSON = string(saved)
	}
	current, err := json.Marshal(a.planConfig)
	if err != nil {
		return false
	}
	return st.baselineJSON != string(current)
}

// switchPlan 切换当前编辑的方案，并读出它最新的版本。
func (a *app) switchPlan(id string) {
	if id == a.selectedPlanID {
		return
	}
	a.selectedPlanID = id
	a.versionIndex = -1
	a.planError = ""
	a.planMessage = ""
	a.reloadVersions(context.Background())
	a.loadPlanConfig()
}

func (a *app) planConfigBar(p uiPalette) {
	t := p.theme
	plan := a.selectedPlan()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
		ui.Column().Style(s.Width(t.Space(80)), s.NoShrink(true)).Children(func() {
			a.codeSelect(&a.selectedPlanID, a.planChoices(), locales.PlanSelectorLabel(), func(value string) {
				a.switchPlan(value)
				a.bump()
			})
		})
		if plan != nil {
			kindBadge(p, plan.Kind, a.kindLabel(plan.Kind))
		}
	})
}

func (a *app) planChoices() []planOption {
	options := make([]planOption, 0, len(a.plans))
	for _, plan := range a.plans {
		options = append(options, planOption{strconv.FormatInt(plan.ID, 10), plan.Name})
	}
	return options
}

// planSection 用表单分组卡片显示方案的一个分区。
func (a *app) planSection(p uiPalette, title, desc string, body func()) {
	formGroup(p, title, desc, nil, body)
}

// codeSelect 是保存代码的下拉框，选项文字跟随语言。
func (a *app) codeSelect(value *string, options []planOption, label string, onChange func(string)) {
	a.planFieldSeq++
	labels := make([]string, 0, len(options))
	chosenLabel := ""
	for _, option := range options {
		labels = append(labels, option.label)
		if option.code == *value {
			chosenLabel = option.label
		}
	}
	if chosenLabel == "" && len(labels) > 0 {
		chosenLabel = labels[0]
	}
	current := chosenLabel
	selectField("plan-code-"+strconv.Itoa(a.planFieldSeq), &current, labels, label, func() {
		for _, option := range options {
			if option.label == current {
				if onChange != nil {
					onChange(option.code)
				} else {
					*value = option.code
					a.bumpDirty()
				}
				break
			}
		}
	}).Style(s.Width(s.Fill))
}

func (a *app) codeField(value *string, options []planOption, label string) {
	a.codeSelect(value, options, label, nil)
}

// toggleCodes 是多选开关组，直接读写配置里的代码列表。
func (a *app) toggleCodes(values *[]string, options []planOption, label string) {
	items := make([]toggleCodeOption, 0, len(options))
	for _, option := range options {
		items = append(items, toggleCodeOption{code: option.code, label: option.label})
	}
	toggleCodeGroup(values, items, label, a.bumpDirty)
}

func (a *app) planField(label, desc string, control func()) {
	a.planFieldSeq++
	p := uiPaletteFor()
	formFieldItem(p, label, desc, false, control)
}

func (a *app) planBasicsSection(p uiPalette) {
	a.planSection(p, locales.PlanSectionBasics(), "", func() {
		a.planField(locales.PlanNameLabel(), "", func() {
			textField(&a.planConfig.Name, locales.PlanNameLabel(), "", a.bumpDirty)
		})
		a.planField(locales.PlanDescriptionLabel(), "", func() {
			textAreaField(&a.planConfig.Description, locales.PlanDescriptionLabel(), "", 2, 4, a.bumpDirty)
		})
	})
}

func (a *app) planScopeSection(p uiPalette) {
	a.planSection(p, locales.PlanSectionScope(), "", func() {
		a.planField(locales.PlanGradesLabel(), "", func() {
			a.toggleCodes(&a.planConfig.AppliesTo.Grades, planGradeChoices(), locales.PlanGradesLabel())
		})
		a.planField(locales.PlanExamTypesLabel(), "", func() {
			a.toggleCodes(&a.planConfig.AppliesTo.ExamTypes, planExamTypeChoices(), locales.PlanExamTypesLabel())
		})
	})
}

func (a *app) planDataSection(p uiPalette) {
	t := p.theme
	a.planSection(p, locales.PlanSectionData(), "", func() {
		ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(60)), s.Fr(1).Min(t.Space(60)))), s.Gap(t.Space(4))).Children(func() {
			a.planField(locales.PlanValidStudentLabel(), "", func() {
				a.codeField(&a.planConfig.Data.ValidStudent, []planOption{
					{"registered_and_scored", locales.PlanValidRegisteredAndScored()},
					{"registered", locales.PlanValidRegistered()},
					{"scored", locales.PlanValidScored()},
				}, locales.PlanValidStudentLabel())
			})
			a.planField(locales.PlanBaselineSourceLabel(), "", func() {
				a.codeField(&a.planConfig.Data.BaselineSource, []planOption{
					{"zhongkao", locales.PlanBaselineZhongkao()},
					{"placement", locales.PlanBaselinePlacement()},
					{"previous_exam", locales.PlanBaselinePreviousExam()},
					{"imported", locales.PlanBaselineImported()},
				}, locales.PlanBaselineSourceLabel())
			})
			a.planField(locales.PlanGradeAverageLabel(), "", func() {
				a.codeField(&a.planConfig.Data.GradeAverage, []planOption{
					{"total_row", locales.PlanGradeAverageTotalRow()},
					{"class_row", locales.PlanGradeAverageClassRow()},
				}, locales.PlanGradeAverageLabel())
			})
		})
		a.planField(locales.PlanExcludeFlagsLabel(), "", func() {
			a.toggleCodes(&a.planConfig.Data.ExcludeFlags, []planOption{
				{"absent", locales.PlanFlagAbsent()},
				{"violation", locales.PlanFlagViolation()},
				{"cheating", locales.PlanFlagCheating()},
				{"invalid", locales.PlanFlagInvalid()},
				{"not_selected", locales.PlanFlagNotSelected()},
			}, locales.PlanExcludeFlagsLabel())
		})
		a.planField(locales.PlanExcludeStatusLabel(), "", func() {
			a.toggleCodes(&a.planConfig.Data.ExcludeStatus, []planOption{
				{"transferred", locales.PlanStatusTransferred()},
				{"suspended", locales.PlanStatusSuspended()},
				{"borrowed", locales.PlanStatusBorrowed()},
				{"left_school", locales.PlanStatusLeftSchool()},
			}, locales.PlanExcludeStatusLabel())
		})
	})
}

func (a *app) planWalkingSection(p uiPalette) {
	t := p.theme
	a.planSection(p, locales.PlanSectionWalking(), "", func() {
		ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(60)), s.Fr(1).Min(t.Space(60)))), s.Gap(t.Space(4))).Children(func() {
			a.planField(locales.PlanWalkingCountInLabel(), "", func() {
				a.codeField(&a.planConfig.Data.Walking.CountIn, []planOption{
					{"teaching_group", locales.PlanWalkingTeachingGroup()},
					{"admin_class", locales.PlanWalkingAdminClass()},
				}, locales.PlanWalkingCountInLabel())
			})
			a.planField(locales.PlanWalkingDoubleCount(), "", func() {
				switchField(&a.planConfig.Data.Walking.AdminClassDoubleCount, locales.PlanWalkingDoubleCount(), a.bumpDirty)
			})
			a.planField(locales.PlanJapaneseEnglishLabel(), "", func() {
				a.codeField(&a.planConfig.Data.Walking.Japanese.EnglishStatistics, []planOption{
					{"exclude", locales.PlanJapaneseExclude()},
					{"include", locales.PlanJapaneseInclude()},
				}, locales.PlanJapaneseEnglishLabel())
			})
			a.planField(locales.PlanJapaneseTotalLabel(), "", func() {
				a.codeField(&a.planConfig.Data.Walking.Japanese.TotalScore, []planOption{
					{"include", locales.PlanJapaneseInclude()},
					{"exclude", locales.PlanJapaneseExclude()},
				}, locales.PlanJapaneseTotalLabel())
			})
			a.planField(locales.PlanJapaneseRankLabel(), "", func() {
				a.codeField(&a.planConfig.Data.Walking.Japanese.RankGroup, []planOption{
					{"teaching_group", locales.PlanRankTeachingGroup()},
					{"separate", locales.PlanRankSeparate()},
				}, locales.PlanJapaneseRankLabel())
			})
			a.planField(locales.PlanArtSportsRankLabel(), "", func() {
				a.codeField(&a.planConfig.Data.Walking.ArtSports.RankGroup, []planOption{
					{"teaching_group", locales.PlanRankTeachingGroup()},
					{"separate", locales.PlanRankSeparate()},
				}, locales.PlanArtSportsRankLabel())
			})
		})
	})
}

func (a *app) planIndicatorsSection(p uiPalette) {
	t := p.theme
	a.planSection(p, locales.PlanSectionIndicators(), locales.PlanSectionIndicatorsHint(), func() {
		for index := range a.planConfig.Indicators {
			if index > 0 {
				rule()
			}
			indicator := &a.planConfig.Indicators[index]
			key := indicator.Key
			ui.Column().Key("plan-indicator-"+key).
				Style(s.Width(s.Fill), s.Padding(t.Space(2), 0), s.Gap(t.Space(3))).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Text(planIndicatorLabel(key)).Style(s.FontSize(bodySize(t)), s.FontWeight(600))
				})
				ui.Box().Style(s.Columns(s.Tracks(s.Fixed(t.Space(36)), s.Fr(1).Min(t.Space(60)))), s.Gap(t.Space(4))).Children(func() {
					a.planField(locales.PlanPointsLabel(), "", func() {
						numberField(&indicator.Points, 0, 100, 1, locales.PlanPointsLabel(), a.bumpDirty)
					})
					a.planField(locales.PlanFormulaLabel(), "", func() {
						a.planFormulaShapeField(p, key, &indicator.Formula)
					})
				})
				if indicator.Merge != nil {
					a.planMergeFields(p, indicator.Merge)
				}
				a.planCapFields(p, indicator)
			})
		}
	})
}

func (a *app) planMergeFields(p uiPalette, merge *assessment.MergeConfig) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
		ui.Text(locales.PlanMergeTitle()).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted))
		ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(50)), s.Fr(1).Min(t.Space(50)))), s.Gap(t.Space(4))).Children(func() {
			a.planField(locales.PlanMergeNumerator(), "", func() {
				a.codeField(&merge.Numerator, []planOption{
					{"sum_members", locales.PlanMergeSumMembers()},
				}, locales.PlanMergeNumerator())
			})
			a.planField(locales.PlanMergeDenominator(), "", func() {
				a.codeField(&merge.Denominator, []planOption{
					{"group_target", locales.PlanMergeGroupTarget()},
					{"sum_member_targets", locales.PlanMergeSumMemberTargets()},
					{"lead_class_target", locales.PlanMergeLeadClassTarget()},
				}, locales.PlanMergeDenominator())
			})
			a.planField(locales.PlanMergeResultRow(), "", func() {
				a.codeField(&merge.ResultRow, []planOption{
					{"lead_class", locales.PlanMergeLeadClass()},
					{"each_member", locales.PlanMergeEachMember()},
					{"new_row", locales.PlanMergeNewRow()},
				}, locales.PlanMergeResultRow())
			})
			a.planField(locales.PlanMergeLeadClassField(), "", func() {
				a.codeField(&merge.LeadClass, []planOption{
					{"designated", locales.PlanMergeLeadDesignated()},
					{"largest_target", locales.PlanMergeLeadLargest()},
					{"first_by_name", locales.PlanMergeLeadFirst()},
				}, locales.PlanMergeLeadClassField())
			})
		})
	})
}

func (a *app) planCapFields(p uiPalette, indicator *assessment.IndicatorConfig) {
	t := p.theme
	on := indicator.Cap != nil
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			switchField(&on, locales.PlanCapLabel(), func() {
				if !on {
					indicator.Cap = nil
				} else if indicator.Cap == nil {
					lo := float64(0)
					hi := indicator.Points
					indicator.Cap = &assessment.CapConfig{Min: &lo, Max: &hi}
				}
				a.bump()
			})
			ui.Text(locales.PlanCapLabel()).Style(s.FontSize(bodySize(t)))
		})
		if indicator.Cap == nil {
			return
		}
		if indicator.Cap.Min == nil {
			lo := float64(0)
			indicator.Cap.Min = &lo
		}
		if indicator.Cap.Max == nil {
			hi := indicator.Points
			indicator.Cap.Max = &hi
		}
		ui.Box().Style(s.Columns(s.Tracks(s.Fixed(t.Space(36)), s.Fixed(t.Space(36)))), s.Gap(t.Space(3))).Children(func() {
			a.planField(locales.PlanCapMinLabel(), "", func() {
				numberField(indicator.Cap.Min, math.Inf(-1), math.Inf(1), 1, locales.PlanCapMinLabel(), a.bumpDirty)
			})
			a.planField(locales.PlanCapMaxLabel(), "", func() {
				numberField(indicator.Cap.Max, math.Inf(-1), math.Inf(1), 1, locales.PlanCapMaxLabel(), a.bumpDirty)
			})
		})
	})
}

func (a *app) planTiersSection(p uiPalette) {
	t := p.theme
	a.planSection(p, locales.PlanSectionTiers(), locales.PlanSectionTiersHint(), func() {
		for index := range a.planConfig.Tiers {
			index := index
			tier := &a.planConfig.Tiers[index]
			rowKey := tier.Key
			if rowKey == "" {
				rowKey = fmt.Sprintf("idx-%d", index)
			}
			ui.Row().Key("plan-tier-"+rowKey).Style(s.Width(s.Fill), s.Align(s.End), s.Gap(t.Space(4))).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					a.planField(locales.PlanTierLabel(), "", func() {
						textField(&tier.Label, locales.PlanTierLabel(), "", a.bumpDirty)
					})
				})
				ui.Column().Style(s.Width(t.Space(30)), s.NoShrink(true)).Children(func() {
					a.planField(locales.PlanTierWeightLabel(), "", func() {
						a.planFieldNumber(&tier.Weight, locales.PlanTierWeightLabel())
					})
				})
				remove := dangerIconButton(iconTrash, locales.PlanRemoveRow())
				if len(a.planConfig.Tiers) <= 1 {
					remove.Disabled(true).Tooltip(locales.PlanKeepOneTierTooltip())
				}
				remove.OnClick(func() {
					if index >= 0 && index < len(a.planConfig.Tiers) && len(a.planConfig.Tiers) > 1 {
						a.planConfig.Tiers = append(a.planConfig.Tiers[:index], a.planConfig.Tiers[index+1:]...)
						a.bump()
					}
				})
			})
		}
		plainButton(locales.PlanAddTier()).OnClick(func() {
			n := len(a.planConfig.Tiers) + 1
			tierKey := fmt.Sprintf("tier_%d", n)
			for hasTierKey(a.planConfig.Tiers, tierKey) {
				n++
				tierKey = fmt.Sprintf("tier_%d", n)
			}
			a.planConfig.Tiers = append(a.planConfig.Tiers, assessment.TierConfig{
				Key:    tierKey,
				Label:  fmt.Sprintf("%s %d", locales.PlanTierLabel(), n),
				Weight: 10,
			})
			a.bump()
		})
	})
}

func hasTierKey(tiers []assessment.TierConfig, key string) bool {
	for _, tier := range tiers {
		if tier.Key == key {
			return true
		}
	}
	return false
}

func (a *app) planRankingSection(p uiPalette) {
	t := p.theme
	a.planSection(p, locales.PlanSectionRanking(), "", func() {
		ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(55)), s.Fr(1).Min(t.Space(55)))), s.Gap(t.Space(4))).Children(func() {
			a.planField(locales.PlanRankingGroupLabel(), "", func() {
				group := ""
				switch strings.Join(a.planConfig.Ranking.GroupBy, ",") {
				case "grade,subject":
					group = "grade_subject"
				case "grade":
					group = "grade"
				case "school":
					group = "school"
				}
				a.codeSelect(&group, []planOption{
					{"grade_subject", locales.PlanRankingGradeSubject()},
					{"grade", locales.PlanRankingGrade()},
					{"school", locales.PlanRankingSchool()},
				}, locales.PlanRankingGroupLabel(), func(value string) {
					switch value {
					case "grade_subject":
						a.planConfig.Ranking.GroupBy = []string{"grade", "subject"}
					case "grade":
						a.planConfig.Ranking.GroupBy = []string{"grade"}
					case "school":
						a.planConfig.Ranking.GroupBy = []string{"school"}
					}
					a.bumpDirty()
				})
			})
			a.planField(locales.PlanTieModeLabel(), "", func() {
				a.codeField(&a.planConfig.Ranking.TieMode, []planOption{
					{"competition", locales.PlanTieCompetition()},
					{"dense", locales.PlanTieDense()},
					{"ordinal", locales.PlanTieOrdinal()},
				}, locales.PlanTieModeLabel())
			})
			a.planField(locales.PlanBoundaryModeLabel(), "", func() {
				a.codeSelect(&a.planConfig.Ranking.Boundary.Mode, []planOption{
					{"ratio", locales.PlanBoundaryRatio()},
					{"manual", locales.PlanBoundaryManual()},
				}, locales.PlanBoundaryModeLabel(), func(value string) {
					if a.planConfig.Ranking.Boundary.Mode != value {
						a.planConfig.Ranking.Boundary.Mode = value
						a.bump()
					}
				})
			})
		})
		if a.planConfig.Ranking.Boundary.Mode == "ratio" {
			a.planBoundaryRatioField(p)
			a.planOverrides(p)
		} else {
			a.planManualBoundaries(p)
		}
		ui.Text(locales.PlanTierPointsHint()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
		ui.Box().Style(s.Columns(s.Tracks(s.Fixed(t.Space(32)), s.Fixed(t.Space(32)), s.Fixed(t.Space(32)))), s.Gap(t.Space(3))).Children(func() {
			for index := range a.planConfig.Ranking.Points {
				index := index
				a.planField(fmt.Sprintf(locales.PlanTierPointsItem(), index+1), "", func() {
					numberField(&a.planConfig.Ranking.Points[index], 0, math.Inf(1), 1,
						fmt.Sprintf(locales.PlanTierPointsItem(), index+1), a.bumpDirty)
				})
			}
		})
	})
}

// planBoundaryRatioField 是比例模式分档边界的选项表单：
// 输入均等份数生成一档与二档边界表达式；
// 自定义表达式只读回显，改动份数后覆盖。
func (a *app) planBoundaryRatioField(p uiPalette) {
	t := p.theme
	boundary := &a.planConfig.Ranking.Boundary
	matched := assessment.BoundaryRatioParts(boundary.First, boundary.Second)
	display := matched
	if display == 0 {
		display = 3
	}
	partsSig := ui.NewSignal(display)
	customSig := ui.NewSignal(matched == 0)
	ui.Dynamic(func() {
		if !customSig.Get() {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
			ui.Text(locales.PlanBoundaryCustomEcho()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
			ui.Row().Style(s.Gap(t.Space(3))).Children(func() {
				ui.Text(boundary.First).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
				ui.Text(boundary.Second).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
			})
		})
	})
	a.planField(locales.PlanBoundaryPartsLabel(), "", func() {
		value := float64(display)
		numberField(&value, 2, 10, 1, locales.PlanBoundaryPartsLabel(), func() {
			parts := int(math.Round(value))
			boundary.First, boundary.Second = assessment.BoundaryRatioFormulas(parts)
			partsSig.Set(parts)
			customSig.Set(false)
			a.bumpDirty()
		})
	})
	ui.Text(func() string {
		d := partsSig.Get()
		return fmt.Sprintf(locales.PlanBoundaryPartsPreview(), d, d, d-1, d)
	}).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
}

func (a *app) planOverrides(p uiPalette) {
	t := p.theme
	st := a.planRuntime()
	st.overrideKeys = st.syncKeys(st.overrideKeys, len(a.planConfig.Ranking.Boundary.Overrides))
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		ui.Text(locales.PlanOverridesLabel()).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted))
		for index := range a.planConfig.Ranking.Boundary.Overrides {
			index := index
			row := &a.planConfig.Ranking.Boundary.Overrides[index]
			rowKey := st.overrideKeys[index]
			ui.Row().Key("plan-override-"+strconv.FormatUint(rowKey, 10)).Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.End), s.Gap(t.Space(4))).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(140)).Children(func() {
					a.planField(locales.PlanOverrideSubject(), "", func() {
						a.codeField(&row.Subject, planSubjectChoices(), locales.PlanOverrideSubject())
					})
				})
				ui.Column().Style(s.Width(t.Space(36)), s.NoShrink(true)).Children(func() {
					a.planField(locales.PlanOverrideCount(), "", func() {
						intField(&row.N, 1, 1000, locales.PlanOverrideCount(), a.bumpDirty).Style(s.Width(s.Fill))
					})
				})
				ui.Column().Style(s.Width(t.Space(36)), s.NoShrink(true)).Children(func() {
					a.planField(locales.PlanOverrideFirst(), "", func() {
						intField(&row.First, 1, 1000, locales.PlanOverrideFirst(), a.bumpDirty).Style(s.Width(s.Fill))
					})
				})
				ui.Column().Style(s.Width(t.Space(36)), s.NoShrink(true)).Children(func() {
					a.planField(locales.PlanOverrideSecond(), "", func() {
						intField(&row.Second, 1, 1000, locales.PlanOverrideSecond(), a.bumpDirty).Style(s.Width(s.Fill))
					})
				})
				dangerIconButton(iconTrash, locales.PlanRemoveRow()).OnClick(func() {
					if index >= 0 && index < len(a.planConfig.Ranking.Boundary.Overrides) {
						a.planConfig.Ranking.Boundary.Overrides = append(
							a.planConfig.Ranking.Boundary.Overrides[:index],
							a.planConfig.Ranking.Boundary.Overrides[index+1:]...)
						st.overrideKeys = removeKeyAt(st.overrideKeys, index)
						a.bump()
					}
				})
			})
		}
		plainButton(locales.PlanAddOverride()).OnClick(func() {
			a.planConfig.Ranking.Boundary.Overrides = append(a.planConfig.Ranking.Boundary.Overrides,
				assessment.BoundaryOverride{Subject: "chinese", N: 1, First: 1, Second: 1})
			a.bump()
		})
	})
}

func (a *app) planManualBoundaries(p uiPalette) {
	t := p.theme
	st := a.planRuntime()
	st.manualKeys = st.syncKeys(st.manualKeys, len(a.planConfig.Ranking.Boundary.Manual))
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		ui.Text(locales.PlanManualLabel()).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted))
		for index := range a.planConfig.Ranking.Boundary.Manual {
			index := index
			row := &a.planConfig.Ranking.Boundary.Manual[index]
			rowKey := st.manualKeys[index]
			ui.Row().Key("plan-manual-"+strconv.FormatUint(rowKey, 10)).Style(s.Width(s.Fill), s.Align(s.End), s.Gap(t.Space(4))).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					a.planField(locales.PlanOverrideSubject(), "", func() {
						a.codeField(&row.Subject, planSubjectChoices(), locales.PlanOverrideSubject())
					})
				})
				ui.Column().Style(s.Width(t.Space(24)), s.NoShrink(true)).Children(func() {
					a.planField(locales.PlanOverrideFirst(), "", func() {
						first := float64(row.First)
						numberField(&first, 0, math.Inf(1), 1, locales.PlanOverrideFirst(), func() {
							row.First = int(math.Round(first))
							a.bumpDirty()
						})
					})
				})
				ui.Column().Style(s.Width(t.Space(24)), s.NoShrink(true)).Children(func() {
					a.planField(locales.PlanOverrideSecond(), "", func() {
						second := float64(row.Second)
						numberField(&second, 0, math.Inf(1), 1, locales.PlanOverrideSecond(), func() {
							row.Second = int(math.Round(second))
							a.bumpDirty()
						})
					})
				})
				dangerIconButton(iconTrash, locales.PlanRemoveRow()).OnClick(func() {
					if index >= 0 && index < len(a.planConfig.Ranking.Boundary.Manual) {
						a.planConfig.Ranking.Boundary.Manual = append(
							a.planConfig.Ranking.Boundary.Manual[:index],
							a.planConfig.Ranking.Boundary.Manual[index+1:]...)
						st.manualKeys = removeKeyAt(st.manualKeys, index)
						a.bump()
					}
				})
			})
		}
		plainButton(locales.PlanAddManual()).OnClick(func() {
			a.planConfig.Ranking.Boundary.Manual = append(a.planConfig.Ranking.Boundary.Manual,
				assessment.ManualBoundary{Subject: "chinese", First: 1, Second: 1})
			a.bump()
		})
	})
}

func (a *app) planFieldNumber(value *float64, label string) {
	numberField(value, 0, math.Inf(1), 1, label, a.bumpDirty)
}

func (a *app) planPersonalSection(p uiPalette) {
	t := p.theme
	a.planSection(p, locales.PlanSectionPersonal(), "", func() {
		ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(60)), s.Fr(1).Min(t.Space(60)))), s.Gap(t.Space(4))).Children(func() {
			a.planField(locales.PlanPersonalModeLabel(), "", func() {
				a.codeField(&a.planConfig.Personal.Mode, []planOption{
					{"top_two_average", locales.PlanPersonalTopTwo()},
					{"weighted_by_count", locales.PlanPersonalWeighted()},
					{"average_all", locales.PlanPersonalAverageAll()},
					{"top_one", locales.PlanPersonalTopOne()},
					{"lowest_one", locales.PlanPersonalLowestOne()},
				}, locales.PlanPersonalModeLabel())
			})
			a.planField(locales.PlanPersonalScopeLabel(), "", func() {
				a.codeField(&a.planConfig.Personal.Scope, []planOption{
					{"per_grade", locales.PlanPersonalScopePerGrade()},
				}, locales.PlanPersonalScopeLabel())
			})
		})
	})
}

func (a *app) planProgramsSection(p uiPalette) {
	t := p.theme
	st := a.planRuntime()
	st.programKeys = st.syncKeys(st.programKeys, len(a.planConfig.Programs))
	a.planSection(p, locales.PlanSectionPrograms(), locales.PlanSectionProgramsHint(), func() {
		for index := range a.planConfig.Programs {
			if index > 0 {
				rule()
			}
			index := index
			program := &a.planConfig.Programs[index]
			rowKey := st.programKeys[index]
			ui.Column().Key("plan-program-"+strconv.FormatUint(rowKey, 10)).
				Style(s.Width(s.Fill), s.Padding(t.Space(2), 0), s.Gap(t.Space(3))).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Textf("%s %d", locales.PlanProgramTitle(), index+1).
						Style(s.FontSize(bodySize(t)), s.FontWeight(600))
					ui.Spacer()
					dangerIconButton(iconTrash, locales.PlanRemoveRow()).OnClick(func() {
						if index >= 0 && index < len(a.planConfig.Programs) {
							a.planConfig.Programs = append(a.planConfig.Programs[:index], a.planConfig.Programs[index+1:]...)
							st.programKeys = removeKeyAt(st.programKeys, index)
							a.bump()
						}
					})
				})
				ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(45)), s.Fr(1).Min(t.Space(45)), s.Fr(1).Min(t.Space(45)))), s.Gap(t.Space(3))).Children(func() {
					a.planProgramExamType(p, program)
					a.planProgramGrade(p, program)
					a.planField(locales.PlanProgramCohort(), "", func() {
						textField(&program.When.Cohort, locales.PlanProgramCohort(), locales.PlanProgramAny(), a.bumpDirty)
					})
				})
				ui.Text(locales.PlanProgramOverrides()).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted))
				for _, key := range []string{"improvement", "pass", "completion"} {
					key := key
					ui.Column().Key("plan-program-ind-" + key).Style(s.Width(s.Fill)).Children(func() {
						a.planField(planIndicatorLabel(key), "", func() {
							if key == "completion" {
								a.planCompletionOverrideField(p, program)
								return
							}
							a.planProgramOverrideField(program, key)
						})
					})
				}
			})
		}
		plainButton(locales.PlanAddProgram()).OnClick(func() {
			a.planConfig.Programs = append(a.planConfig.Programs, assessment.ProgramConfig{
				When:               assessment.ProgramWhen{ExamType: "gaokao"},
				IndicatorOverrides: map[string]assessment.IndicatorOverride{},
			})
			a.bump()
		})
	})
}

func (a *app) planProgramExamType(p uiPalette, program *assessment.ProgramConfig) {
	options := append([]planOption{{"", locales.PlanProgramAny()}}, planExamTypeChoices()...)
	a.planField(locales.PlanProgramExamType(), "", func() {
		a.codeField(&program.When.ExamType, options, locales.PlanProgramExamType())
	})
}

// planProgramOverrideField 是提升率与达线率覆盖表达式的原始输入。
func (a *app) planProgramOverrideField(program *assessment.ProgramConfig, key string) {
	formula := ""
	if program.IndicatorOverrides != nil {
		formula = program.IndicatorOverrides[key].Formula
	}
	textField(&formula, planIndicatorLabel(key), "", func() {
		a.setProgramOverride(program, key, formula)
		a.bumpDirty()
	})
}

// setProgramOverride 把覆盖表达式写入专项规则；输入阶段保留首尾空格，仅空字符串移除该指标覆盖。
func (a *app) setProgramOverride(program *assessment.ProgramConfig, key, formula string) {
	switch {
	case formula == "" && program.IndicatorOverrides != nil:
		delete(program.IndicatorOverrides, key)
	case formula != "":
		if program.IndicatorOverrides == nil {
			program.IndicatorOverrides = map[string]assessment.IndicatorOverride{}
		}
		program.IndicatorOverrides[key] = assessment.IndicatorOverride{Formula: formula}
	}
}

// planCompletionOverrideField 是完成率覆盖表达式的选项表单：
// 目标完成率与本科达线率按权重合成；
// 自定义表达式只读回显，重选形状后覆盖。
func (a *app) planCompletionOverrideField(p uiPalette, program *assessment.ProgramConfig) {
	t := p.theme
	formula := ""
	if program.IndicatorOverrides != nil {
		formula = program.IndicatorOverrides["completion"].Formula
	}
	weights, weighted := assessment.ParseCompletionWeights(formula)
	code := "none"
	switch {
	case formula != "" && weighted:
		code = "weighted"
	case formula != "":
		code = planFormulaShapeOther
	}
	options := []planOption{
		{code: "none", label: locales.PlanProgramOverrideNone()},
		{code: "weighted", label: locales.PlanCompletionWeightedLabel()},
	}
	if code == planFormulaShapeOther {
		options = append(options, planOption{code: planFormulaShapeOther, label: locales.PlanFormulaCustom()})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1.5))).Children(func() {
		a.codeSelect(&code, options, planIndicatorLabel("completion"), func(value string) {
			switch value {
			case "none":
				a.setProgramOverride(program, "completion", "")
			case "weighted":
				a.setProgramOverride(program, "completion", assessment.CompletionWeightsFormula(0.6, 0.4))
			}
			a.bump()
		})
		if code == planFormulaShapeOther {
			ui.Text(formula).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(formula)
			return
		}
		if code != "weighted" {
			return
		}
		targetWeight := weights.TargetCompletion
		undergraduateWeight := weights.Undergraduate
		targetSig := ui.NewSignal(targetWeight)
		undergradSig := ui.NewSignal(undergraduateWeight)
		updateWeights := func() {
			targetSig.Set(targetWeight)
			undergradSig.Set(undergraduateWeight)
			a.setProgramOverride(program, "completion",
				assessment.CompletionWeightsFormula(targetWeight, undergraduateWeight))
			a.bumpDirty()
		}
		ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(28)), s.Fr(1).Min(t.Space(28)))), s.Gap(t.Space(3))).Children(func() {
			a.planWeightInput(p, locales.PlanCompletionWeightCompletion(), &targetWeight, updateWeights)
			a.planWeightInput(p, locales.PlanCompletionWeightUndergraduate(), &undergraduateWeight, updateWeights)
		})
		ui.Text(func() string {
			return fmt.Sprintf(locales.PlanCompletionWeightedPreview(),
				assessment.FormatWeight(targetSig.Get()), assessment.FormatWeight(undergradSig.Get()))
		}).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
	})
}

// planWeightInput 是 0 到 1 的权重输入，标签在控件上方。
func (a *app) planWeightInput(p uiPalette, label string, value *float64, onChange func()) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(0.5))).Children(func() {
		ui.Text(label).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
		numberField(value, 0, 1, 0.05, label, onChange)
	})
}

func (a *app) planProgramGrade(p uiPalette, program *assessment.ProgramConfig) {
	options := append([]planOption{{"", locales.PlanProgramAny()}}, planGradeChoices()...)
	a.planField(locales.PlanProgramGrade(), "", func() {
		a.codeField(&program.When.Grade, options, locales.PlanProgramGrade())
	})
}

func (a *app) planValidationSection(p uiPalette) {
	t := p.theme
	a.planSection(p, locales.PlanSectionValidation(), "", func() {
		a.planField(locales.PlanValidationBlockingLabel(), "", func() {
			a.toggleCodes(&a.planConfig.Validation.Blocking, []planOption{
				{"missing_required_column", locales.PlanIssueMissingColumn()},
				{"duplicate_student", locales.PlanIssueDuplicateStudent()},
				{"zero_target_base", locales.PlanIssueZeroTarget()},
			}, locales.PlanValidationBlockingLabel())
		})
		a.planField(locales.PlanValidationWarningLabel(), "", func() {
			a.toggleCodes(&a.planConfig.Validation.Warning, []planOption{
				{"count_mismatch", locales.PlanIssueCountMismatch()},
				{"missing_score_without_flag", locales.PlanIssueMissingScore()},
			}, locales.PlanValidationWarningLabel())
		})
		a.planField(locales.PlanZeroTargetActionLabel(), "", func() {
			a.codeField(&a.planConfig.Validation.ZeroTarget.Action, []planOption{
				{"pause_and_prompt", locales.PlanZeroPausePrompt()},
				{"pause_and_exclude", locales.PlanZeroPauseExclude()},
			}, locales.PlanZeroTargetActionLabel())
		})
		ui.Box().Style(s.Columns(s.Tracks(s.Fr(1).Min(t.Space(55)), s.Fr(1).Min(t.Space(55)))), s.Gap(t.Space(2))).Children(func() {
			a.planSwitch(&a.planConfig.Validation.ZeroTarget.AllowNotParticipating, locales.PlanZeroAllowSkip())
			a.planSwitch(&a.planConfig.Validation.ZeroTarget.RecomputeAfterFill, locales.PlanZeroRecompute())
			a.planSwitch(&a.planConfig.Validation.ZeroTarget.Audit, locales.PlanZeroAudit())
			a.planSwitch(&a.planConfig.Validation.ZeroTarget.RecheckBeforeExport, locales.PlanZeroRecheck())
		})
	})
}

func (a *app) planSwitch(value *bool, label string) {
	t := uiPaletteFor().theme
	ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		switchField(value, label, a.bumpDirty)
		ui.Text(label).Style(s.FontSize(bodySize(t)))
	})
}

func (a *app) planSaveBar(p uiPalette) {
	a.ensureSignals()
	c := ui.Current()
	t := p.theme
	ui.Dynamic(func() {
		a.dirtyRev.Get()
		dirty := a.planConfigDirty()
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.Gap(t.Space(2)), s.Padding(t.Space(1), 0, 0, 0)).Children(func() {
			if dirty {
				badge(p, locales.UnsavedGuardTitle(), toneWarning)
				ui.Spacer()
				plainButton(locales.UnsavedGuardDiscard()).OnClick(func() {
					a.loadPlanConfig()
					a.planError = ""
					a.bump()
				})
			} else {
				ui.Text(locales.PlanSaveHint()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			}
			plainButton(locales.PlanSaveAsNewBtn()).OnClick(func() {
				a.planError = ""
				a.planMessage = ""
				a.planRuntime().saveAsName = a.planConfig.Name
				a.planSaveChoice = planSaveAsking
				a.bump()
			})
			updateBtn := labelledButton(locales.PlanSaveUpdateBtn(), nil, dirty)
			updateBtn.Disabled(!dirty)
			updateBtn.OnClick(func() {
				a.planError = ""
				a.planMessage = ""
				a.savePlan(true)
				if a.planError != "" {
					c.Toast(localizeErrorMessage(a.planError))
				} else if a.planMessage != "" {
					c.Toast(a.planMessage)
					a.planMessage = ""
				}
				a.bump()
			})
		})
	})
}

func (a *app) planSaveDialog(p uiPalette) {
	c := ui.Current()
	t := p.theme
	st := a.planRuntime()
	open := a.planSaveChoice == planSaveAsking
	modal(&open, modalProps{
		Key:        "plan-save",
		Title:      locales.PlanSaveAsNewBtn(),
		OkText:     locales.PlanSaveAsNewBtn(),
		CancelText: locales.PlanCancel(),
		Width:      modalWidthCompact,
		OnOk: func() {
			a.planConfig.Name = st.saveAsName
			a.savePlan(false)
			if a.planError != "" {
				c.Toast(localizeErrorMessage(a.planError))
				a.bump()
				return
			}
			a.planSaveChoice = planSaveNone
			if a.planMessage != "" {
				c.Toast(a.planMessage)
				a.planMessage = ""
			}
			a.bump()
		},
		OnClose: func() {
			a.planSaveChoice = planSaveNone
			a.bump()
		},
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
			a.dialogField("plan-save-as-name", locales.PlanNameLabel(), "", func() {
				textField(&st.saveAsName, locales.PlanNameLabel(), "")
			})
			if a.planError != "" {
				inlineNotice(p, noticeDanger, a.planError)
			}
		})
	})
}

// savePlan 保存可视化配置。update 为真时更新当前方案，否则保存成新的方案。
// 两种保存都会发布结果，核算页可以直接选用。
func (a *app) savePlan(update bool) {
	for index := range a.planConfig.Programs {
		overrides := a.planConfig.Programs[index].IndicatorOverrides
		for key, ov := range overrides {
			trimmed := strings.TrimSpace(ov.Formula)
			if trimmed == "" {
				delete(overrides, key)
			} else if trimmed != ov.Formula {
				ov.Formula = trimmed
				overrides[key] = ov
			}
		}
	}
	a.planConfig.Name = strings.TrimSpace(a.planConfig.Name)
	if a.planConfig.Name == "" {
		a.planError = locales.PlanNameRequired()
		return
	}
	if msg := validateRuneLength(a.planConfig.Name, locales.PlanNameLabel(), maxNameRunes); msg != "" {
		a.planError = msg
		return
	}
	if msg := validateRuneLength(a.planConfig.Description, locales.PlanDescriptionLabel(), maxDescRunes); msg != "" {
		a.planError = msg
		return
	}
	ctx := context.Background()
	current := a.selectedPlan()
	var version store.PlanVersion
	if update {
		if current == nil {
			a.planError = locales.PlanSelectHint()
			return
		}
		saved, err := a.store.UpdatePlan(ctx, current.ID, a.planConfig, "", "local")
		if err != nil {
			a.planError = err.Error()
			return
		}
		version = saved
	} else {
		name := a.planConfig.Name
		for _, plan := range a.plans {
			if plan.Name == name {
				a.planError = locales.PlanNameTaken()
				return
			}
		}
		config := a.planConfig
		config.Name = name
		plan, saved, err := a.store.CreatePlan(ctx, store.CreatePlanInput{
			Name:          name,
			Kind:          "user",
			Description:   config.Description,
			BaseVersionID: a.planConfigVersionID,
			Config:        config,
			CreatedBy:     "local",
		})
		if err != nil {
			a.planError = err.Error()
			return
		}
		version = saved
		a.reloadPlans(ctx)
		a.selectedPlanID = strconv.FormatInt(plan.ID, 10)
		a.versionIndex = -1
		a.reloadVersions(ctx)
	}
	if version.Status == "draft" {
		if err := a.store.Publish(ctx, version.ID, "local"); err != nil {
			a.planError = err.Error()
			return
		}
	}
	a.planError = ""
	a.reloadPlans(ctx)
	a.versionIndex = -1
	a.reloadVersions(ctx)
	if update {
		a.planMessage = locales.PlanSavedToast()
	} else {
		a.planMessage = fmt.Sprintf(locales.PlanSavedNewToast(), a.selectedPlanName())
	}
	a.loadPlanConfig()
}

func (a *app) selectedPlanName() string {
	if plan := a.selectedPlan(); plan != nil {
		return plan.Name
	}
	return a.planConfig.Name
}
