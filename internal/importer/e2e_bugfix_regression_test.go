package importer

import (
	"testing"

	"tally/internal/excel"
	"tally/internal/store"
)

func TestParseWideCutoffSheetDeduplicatesUnknownSubjectWarnings(t *testing.T) {
	subjects := []store.Subject{
		{Key: "chinese", Name: "语文", Enabled: true, Assessed: true},
		{Key: "math", Name: "数学", Enabled: true, Assessed: true},
	}
	table := excel.Table{
		Sheet:     "各科分数线",
		HeaderRow: 2,
		LeadRows: []excel.TableRow{
			{Number: 1, Values: []string{"总分(物理)", "", "", "总分(历史)", "", ""}},
		},
		Headers: []string{"科目", "特控线", "本科线", "科目", "特控线", "本科线"},
		Rows: []excel.TableRow{
			{Number: 3, Values: []string{"总分", "500", "400", "总分", "510", "410"}},
			{Number: 4, Values: []string{"语文", "110", "95", "语文", "112", "96"}},
			{Number: 14, Values: []string{"小语种", "90", "70", "小语种", "92", "72"}},
		},
	}
	_, issues, err := parseWideCutoffSheet(table, subjects)
	if err != nil {
		t.Fatalf("parseWideCutoffSheet failed: %v", err)
	}
	skippedCount := 0
	for _, iss := range issues {
		if iss.Code == "cutoff_subject_skipped" {
			skippedCount++
		}
	}
	if skippedCount != 1 {
		t.Fatalf("expected exactly 1 deduplicated cutoff_subject_skipped warning for row 14 小语种, got %d: %+v", skippedCount, issues)
	}
}
