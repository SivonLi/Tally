package assessment_test

import (
	"strings"
	"testing"

	"tally/internal/assessment"
)

func TestDefaultConfigFormulasAreValid(t *testing.T) {
	if err := assessment.DefaultConfig().ValidateFormulas(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateFormulasRejectsUnknownVariable(t *testing.T) {
	config := assessment.DefaultConfig()
	config.Indicators[0].Formula = "class.missing"
	err := config.ValidateFormulas()
	if err == nil || !strings.Contains(err.Error(), "未知变量") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateFormulasRejectsMissingIndicatorReference(t *testing.T) {
	config := assessment.DefaultConfig()
	config.Indicators[2].Formula = `indicator["missing"]`
	err := config.ValidateFormulas()
	if err == nil || !strings.Contains(err.Error(), "不存在的指标") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateFormulasRejectsCycle(t *testing.T) {
	config := assessment.DefaultConfig()
	config.Indicators[0].Formula = `indicator["pass"]`
	config.Indicators[1].Formula = `indicator["improvement"]`
	err := config.ValidateFormulas()
	if err == nil || !strings.Contains(err.Error(), "循环引用") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateFormulasRejectsInvalidBoundaryFormula(t *testing.T) {
	config := assessment.DefaultConfig()
	config.Ranking.Boundary.First = "unknown_var / 2"
	if err := config.ValidateFormulas(); err == nil {
		t.Fatal("expected error for invalid boundary.first formula, got nil")
	}

	config2 := assessment.DefaultConfig()
	config2.Ranking.Boundary.Second = "n / 0"
	if err := config2.ValidateFormulas(); err == nil {
		t.Fatal("expected error for non-finite boundary.second formula, got nil")
	}
}

func TestValidateFormulasRejectsProgramOverrideCycle(t *testing.T) {
	config := assessment.DefaultConfig()
	config.Programs = append(config.Programs, assessment.ProgramConfig{
		When: assessment.ProgramWhen{ExamType: "monthly"},
		IndicatorOverrides: map[string]assessment.IndicatorOverride{
			"improvement": {Formula: `indicator["pass"]`},
			"pass":        {Formula: `indicator["improvement"]`},
		},
	})
	err := config.ValidateFormulas()
	if err == nil || !strings.Contains(err.Error(), "循环引用") {
		t.Fatalf("expected cycle error for program overrides, got %v", err)
	}
}
