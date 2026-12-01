package excel_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"

	"tally/internal/excel"
)

func TestReadCSVTableEncodings(t *testing.T) {
	dir := t.TempDir()
	csvContent := "2026年春学期全校任课教师一览表,,,,,,\n" +
		"年级,类型,选科,班级,班主任,语文,数学\n" +
		"高一,精英,物化生,601班,林青,周明,陈岚\n" +
		",,,,,, \n" +
		",,,602班,郑涛,许哲,沈宁\n"

	// 1. Plain UTF-8
	utf8Path := filepath.Join(dir, "roster_utf8.csv")
	if err := os.WriteFile(utf8Path, []byte(csvContent), 0o644); err != nil {
		t.Fatal(err)
	}
	// 2. UTF-8 with BOM
	bomPath := filepath.Join(dir, "roster_bom.csv")
	bomBytes := append([]byte{0xEF, 0xBB, 0xBF}, []byte(csvContent)...)
	if err := os.WriteFile(bomPath, bomBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	// 3. GBK
	gbkPath := filepath.Join(dir, "roster_gbk.csv")
	gbkBytes, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(csvContent))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gbkPath, gbkBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name      string
		path      string
		wantSheet string
	}{
		{"utf8", utf8Path, "roster_utf8"},
		{"utf8-bom", bomPath, "roster_bom"},
		{"gbk", gbkPath, "roster_gbk"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table, err := excel.ReadCSVTable(tc.path)
			if err != nil {
				t.Fatalf("ReadCSVTable(%s): %v", tc.name, err)
			}
			if table.Sheet != tc.wantSheet {
				t.Fatalf("sheet = %q, want %q", table.Sheet, tc.wantSheet)
			}
			if table.HeaderRow != 2 {
				t.Fatalf("headerRow = %d, want 2", table.HeaderRow)
			}
			if len(table.LeadRows) != 1 || table.LeadRows[0].Number != 1 {
				t.Fatalf("leadRows = %+v", table.LeadRows)
			}
			if len(table.Headers) != 7 || table.Headers[0] != "年级" || table.Headers[3] != "班级" || table.Headers[4] != "班主任" {
				t.Fatalf("headers = %+v", table.Headers)
			}
			if len(table.Rows) != 2 {
				t.Fatalf("rows len = %d, want 2: %+v", len(table.Rows), table.Rows)
			}
			if table.Rows[0].Number != 3 || table.Rows[0].Values[3] != "601班" {
				t.Fatalf("row[0] = %+v", table.Rows[0])
			}
			if table.Rows[1].Number != 5 || table.Rows[1].Values[3] != "602班" {
				t.Fatalf("row[1] = %+v", table.Rows[1])
			}
		})
	}
}

func TestReadTablesFromPathCSVAndXLSX(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "sample.csv")
	if err := os.WriteFile(csvPath, []byte("班级,语文,数学\n601,周明,陈岚\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	csvTables, err := excel.ReadTablesFromPath(csvPath)
	if err != nil {
		t.Fatalf("ReadTablesFromPath(csv): %v", err)
	}
	if len(csvTables) != 1 || len(csvTables[0].Rows) != 1 {
		t.Fatalf("csvTables = %+v", csvTables)
	}

	xlsxPath := filepath.Join(dir, "sample.xlsx")
	wb := excelize.NewFile()
	defer wb.Close()
	if err := wb.SetSheetName("Sheet1", "任课表"); err != nil {
		t.Fatal(err)
	}
	row1 := []any{"班级", "语文", "数学"}
	row2 := []any{"601", "周明", "陈岚"}
	if err := wb.SetSheetRow("任课表", "A1", &row1); err != nil {
		t.Fatal(err)
	}
	if err := wb.SetSheetRow("任课表", "A2", &row2); err != nil {
		t.Fatal(err)
	}
	if err := wb.SaveAs(xlsxPath); err != nil {
		t.Fatal(err)
	}
	xlsxTables, err := excel.ReadTablesFromPath(xlsxPath)
	if err != nil {
		t.Fatalf("ReadTablesFromPath(xlsx): %v", err)
	}
	if len(xlsxTables) != 1 || xlsxTables[0].Sheet != "任课表" || len(xlsxTables[0].Rows) != 1 {
		t.Fatalf("xlsxTables = %+v", xlsxTables)
	}
}
