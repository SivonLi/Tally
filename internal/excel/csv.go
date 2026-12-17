package excel

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

// ReadCSVTable 读取 CSV 文件（支持 UTF-8、UTF-8 BOM 与 GBK 回退），并在前十五行内寻找表头。
func ReadCSVTable(path string) (Table, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Table{}, err
	}
	text, err := decodeCSVBytes(raw)
	if err != nil {
		return Table{}, fmt.Errorf("解码 CSV 文件 %s 失败: %w", filepath.Base(path), err)
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	rows, err := reader.ReadAll()
	if err != nil {
		return Table{}, fmt.Errorf("解析 CSV 文件 %s 失败: %w", filepath.Base(path), err)
	}
	sheet := strings.TrimSpace(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if sheet == "" {
		sheet = "CSV"
	}
	return buildTableFromRows(sheet, rows)
}

// ReadTablesFromPath 读取 .csv 或 .xlsx 文件中的全部工作表。
// 对于多工作表的 .xlsx，前十五行找不到表头的说明页会保留为空表头占位，与工作簿检查一致。
func ReadTablesFromPath(path string) ([]Table, error) {
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		table, err := ReadCSVTable(path)
		if err != nil {
			return nil, err
		}
		return []Table{table}, nil
	}
	workbook, err := Open(path)
	if err != nil {
		return nil, err
	}
	defer workbook.Close()
	sheets := workbook.GetSheetList()
	tables := make([]Table, 0, len(sheets))
	for _, sheet := range sheets {
		table, err := ReadTableFromWorkbook(workbook, sheet)
		if err != nil {
			if strings.Contains(err.Error(), "前十五行没有找到表头") {
				tables = append(tables, Table{Sheet: sheet})
				continue
			}
			return nil, err
		}
		tables = append(tables, table)
	}
	return tables, nil
}

func decodeCSVBytes(raw []byte) (string, error) {
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		raw = raw[3:]
		return string(raw), nil
	}
	if utf8.Valid(raw) {
		return string(raw), nil
	}
	decoded, err := io.ReadAll(transform.NewReader(bytes.NewReader(raw), simplifiedchinese.GBK.NewDecoder()))
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}
