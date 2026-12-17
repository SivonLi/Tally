package assessment

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"tally/internal/formula"
)

// ValidateFormulas 编译方案中的全部公式并检查指标依赖与分档边界公式。
func (c Config) ValidateFormulas() error {
	keys := make(map[string]bool, len(c.Indicators))
	orderedKeys := make([]string, 0, len(c.Indicators))
	for _, indicator := range c.Indicators {
		keys[indicator.Key] = true
		orderedKeys = append(orderedKeys, indicator.Key)
	}
	dependencies := map[string][]string{}
	for _, indicator := range c.Indicators {
		expr, err := formula.Compile(indicator.Formula, formula.Options{CurrentIndicator: indicator.Key})
		if err != nil {
			return fmt.Errorf("指标 %s 的公式无法编译: %w", indicator.Key, err)
		}
		references, err := expr.IndicatorReferences()
		if err != nil {
			return fmt.Errorf("指标 %s 的公式无法读取依赖: %w", indicator.Key, err)
		}
		for _, reference := range references {
			if !keys[reference] {
				return fmt.Errorf("指标 %s 引用了不存在的指标 %s", indicator.Key, reference)
			}
		}
		dependencies[indicator.Key] = references
	}
	if err := detectDependencyCycle(orderedKeys, dependencies, ""); err != nil {
		return err
	}
	for _, program := range c.Programs {
		effectiveDeps := make(map[string][]string, len(dependencies))
		for k, v := range dependencies {
			effectiveDeps[k] = v
		}
		for key, override := range program.IndicatorOverrides {
			if override.Formula == "" {
				continue
			}
			expr, err := formula.Compile(override.Formula, formula.Options{CurrentIndicator: key})
			if err != nil {
				return fmt.Errorf("专项规则中的指标 %s 公式无法编译: %w", key, err)
			}
			references, err := expr.IndicatorReferences()
			if err != nil {
				return fmt.Errorf("专项规则中的指标 %s 公式无法读取依赖: %w", key, err)
			}
			for _, reference := range references {
				if !keys[reference] {
					return fmt.Errorf("专项规则中的指标 %s 引用了不存在的指标 %s", key, reference)
				}
			}
			effectiveDeps[key] = references
		}
		if err := detectDependencyCycle(orderedKeys, effectiveDeps, "专项规则 "); err != nil {
			return err
		}
	}
	for _, item := range []struct {
		label  string
		source string
	}{
		{label: "ranking.boundary.first", source: c.Ranking.Boundary.First},
		{label: "ranking.boundary.second", source: c.Ranking.Boundary.Second},
	} {
		if err := validateBoundaryFormula(item.label, item.source); err != nil {
			return err
		}
	}
	return nil
}

func detectDependencyCycle(orderedKeys []string, dependencies map[string][]string, prefix string) error {
	state := map[string]int{}
	var visit func(string) error
	visit = func(key string) error {
		switch state[key] {
		case 1:
			return fmt.Errorf("%s指标 %s 存在循环引用", prefix, key)
		case 2:
			return nil
		}
		state[key] = 1
		for _, reference := range dependencies[key] {
			if err := visit(reference); err != nil {
				return err
			}
		}
		state[key] = 2
		return nil
	}
	for _, key := range orderedKeys {
		if err := visit(key); err != nil {
			return err
		}
	}
	return nil
}

func validateBoundaryFormula(label, source string) error {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return nil
	}
	const sampleN = 10
	resolved := replaceBoundaryIdentifierN(trimmed, "10")
	expr, err := formula.Compile(resolved, formula.Options{})
	if err != nil {
		return fmt.Errorf("%s 公式无法编译: %w", label, err)
	}
	val, err := expr.Eval(formula.Env{"n": formula.Number(sampleN)})
	if err != nil {
		return fmt.Errorf("%s 公式求值失败: %w", label, err)
	}
	num, ok := val.Number()
	if !ok || math.IsNaN(num) || math.IsInf(num, 0) {
		return fmt.Errorf("%s 公式返回值不是有限数值", label)
	}
	return nil
}

func replaceBoundaryIdentifierN(source, replacement string) string {
	runes := []rune(source)
	var b strings.Builder
	b.Grow(len(source))
	isIdent := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
	}
	for i := 0; i < len(runes); i++ {
		if runes[i] == 'n' {
			prevIdent := i > 0 && isIdent(runes[i-1])
			nextIdent := i+1 < len(runes) && isIdent(runes[i+1])
			if !prevIdent && !nextIdent {
				b.WriteString(replacement)
				continue
			}
		}
		b.WriteRune(runes[i])
	}
	return b.String()
}

// EffectiveFormulas 返回各项指标在给定考试类型与级下实际使用的公式，
// 匹配条件的专项规则覆盖指标公式。
func EffectiveFormulas(c Config, examType, grade string) map[string]string {
	result := make(map[string]string, len(c.Indicators))
	for _, indicator := range c.Indicators {
		source := indicator.Formula
		for _, program := range c.Programs {
			if !programMatches(program.When, examType, grade) {
				continue
			}
			if override, ok := program.IndicatorOverrides[indicator.Key]; ok && override.Formula != "" {
				source = override.Formula
			}
		}
		result[indicator.Key] = source
	}
	return result
}

func programMatches(when ProgramWhen, examType, grade string) bool {
	if when.ExamType != "" && when.ExamType != examType {
		return false
	}
	if when.Grade != "" && when.Grade != grade {
		return false
	}
	return when.Cohort == ""
}
