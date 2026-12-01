package store_test

import (
	"context"
	"testing"

	"tally/internal/store"
)

func TestCreateCohortWithOptionsKeepG3(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)

	graduated, err := s.CreateCohort(ctx, 2020, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if graduated.CurrentPhase != store.PhaseGraduated || graduated.GraduatedAt == nil {
		t.Fatalf("默认往届级应直接毕业：phase=%q graduatedAt=%v", graduated.CurrentPhase, graduated.GraduatedAt)
	}

	kept, err := s.CreateCohortWithOptions(ctx, 2021, 2026, store.CreateCohortOptions{KeepG3: true})
	if err != nil {
		t.Fatal(err)
	}
	if kept.CurrentPhase != store.PhaseG3 || kept.GraduatedAt != nil {
		t.Fatalf("勾选保留高三后应为 g3 在读：phase=%q graduatedAt=%v", kept.CurrentPhase, kept.GraduatedAt)
	}
	if kept.CurrentAcademicYearStart != 2023 {
		t.Fatalf("保留高三的学年起始应为入学年份 +2：got %d", kept.CurrentAcademicYearStart)
	}

	current, err := s.CreateCohortWithOptions(ctx, 2026, 2026, store.CreateCohortOptions{KeepG3: true})
	if err != nil {
		t.Fatal(err)
	}
	if current.CurrentPhase != store.PhaseG1 {
		t.Fatalf("KeepG3 不影响在读级：phase=%q", current.CurrentPhase)
	}
}
