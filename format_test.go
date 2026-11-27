package main

import (
	"math"
	"testing"
	"time"
)

func TestFormatPercentValidatesInput(t *testing.T) {
	cases := []struct {
		ratio float64
		want  string
	}{
		{0, "0.0%"},
		{0.12345, "12.3%"},
		{1, "100.0%"},
		{-0.2, "0.0%"},
		{1.2, "100.0%"},
		{math.NaN(), "-"},
	}
	for _, item := range cases {
		if got := formatPercent(item.ratio); got != item.want {
			t.Fatalf("formatPercent(%v) = %q, want %q", item.ratio, got, item.want)
		}
	}
}

func TestFormatRatioValidatesInput(t *testing.T) {
	cases := []struct {
		ratio float64
		want  string
	}{
		{1.2, "1.20×"},
		{0, "-"},
		{-1, "-"},
		{math.Inf(1), "-"},
		{math.NaN(), "-"},
	}
	for _, item := range cases {
		if got := formatRatio(item.ratio); got != item.want {
			t.Fatalf("formatRatio(%v) = %q, want %q", item.ratio, got, item.want)
		}
	}
}

func TestFormatHelpersExtended(t *testing.T) {
	if got := formatScore(95.26); got != "95.3" {
		t.Fatalf("formatScore(95.26) = %q, want 95.3", got)
	}
	if got := formatScore(math.NaN()); got != "-" {
		t.Fatalf("formatScore(NaN) = %q, want -", got)
	}
	if got := formatBaselineRatio(1.02346); got != "1.0235" {
		t.Fatalf("formatBaselineRatio(1.02346) = %q, want 1.0235", got)
	}
	if got := formatTargetCount(1200); got != "1,200" {
		t.Fatalf("formatTargetCount(1200) = %q, want 1,200", got)
	}
	if got := formatTargetCount(1200.5); got != "1,200.5" {
		t.Fatalf("formatTargetCount(1200.5) = %q, want 1,200.5", got)
	}
	if got := formatTargetCount(math.Inf(1)); got != "-" {
		t.Fatalf("formatTargetCount(Inf) = %q, want -", got)
	}
	if got := formatRank(1205); got != "1,205" {
		t.Fatalf("formatRank(1205) = %q, want 1,205", got)
	}
	if got := formatRank(0); got != "-" {
		t.Fatalf("formatRank(0) = %q, want -", got)
	}
	if got := formatRankOf(12, 1200); got != "12 / 1,200" {
		t.Fatalf("formatRankOf(12, 1200) = %q, want 12 / 1,200", got)
	}
	if got := formatRankOf(0, 1200); got != "-" {
		t.Fatalf("formatRankOf(0, 1200) = %q, want -", got)
	}
	if got := formatBytes(512); got != "512 B" {
		t.Fatalf("formatBytes(512) = %q, want 512 B", got)
	}
	if got := formatBytes(1536); got != "1.5 KB" {
		t.Fatalf("formatBytes(1536) = %q, want 1.5 KB", got)
	}
	if got := formatBytes(2 * 1024 * 1024); got != "2.0 MB" {
		t.Fatalf("formatBytes(2MB) = %q, want 2.0 MB", got)
	}
	if got := formatBytes(3 * 1024 * 1024 * 1024); got != "3.0 GB" {
		t.Fatalf("formatBytes(3GB) = %q, want 3.0 GB", got)
	}
	if got := formatDateTime(time.Time{}); got != "-" {
		t.Fatalf("formatDateTime(zero) = %q, want -", got)
	}
	tm := time.Date(2026, 5, 1, 9, 30, 0, 0, time.Local)
	if got := formatDateTime(tm); got != "2026-05-01 09:30" {
		t.Fatalf("formatDateTime(tm) = %q, want 2026-05-01 09:30", got)
	}
	if got := formatUnclampedPercent(1.25); got != "125.0%" {
		t.Fatalf("formatUnclampedPercent(1.25) = %q, want 125.0%%", got)
	}
	if got := formatUnclampedPercent(-0.05); got != "-5.0%" {
		t.Fatalf("formatUnclampedPercent(-0.05) = %q, want -5.0%%", got)
	}
}

func TestDecodeNamesUsesLocaleSeparator(t *testing.T) {
	setFixedLocale(t, nil, "en")
	if got := decodeNames(`["Alice","Bob"]`); got != "Alice, Bob" {
		t.Fatalf("en decodeNames = %q, want %q", got, "Alice, Bob")
	}
	setFixedLocale(t, nil, "zh-Hans")
	if got := decodeNames(`["张三","李四"]`); got != "张三、李四" {
		t.Fatalf("zh-Hans decodeNames = %q, want %q", got, "张三、李四")
	}
}
