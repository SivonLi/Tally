package importer

import (
	"regexp"
	"strings"

	"tally/internal/excel"
	"tally/internal/store"
)

var (
	// 匹配「546班政治走班和鹭宁班政治合并计算」「卓越班地理走班和鹭宁班地理合并计算」等格式。
	remarkPairMergePattern = regexp.MustCompile(`([^\s，,、；;：:]+?)(?:班)?(语文|数学|英语|外语|物理|化学|生物|历史|地理|政治)走班\s*(?:和|与|、|,|，)\s*([^\s，,、；;：:]+?)(?:班)?(?:语文|数学|英语|外语|物理|化学|生物|历史|地理|政治)?合并计算`)
	// 匹配「地理XXX：走班卓越与鹭宁合并计算（14+4）」「地理：走班卓越与鹭宁合并计算」等格式。
	remarkHeaderMergePattern = regexp.MustCompile(`(语文|数学|英语|外语|物理|化学|生物|历史|地理|政治)[^：:，,；;]{0,16}[：:]\s*走班(.+?)合并计算`)
	// 匹配「卓越走班：物化地4」「542走班：政史地12」等走班备注。
	remarkWalkingPattern = regexp.MustCompile(`^([^\s：:]{1,20})走班[：:]\s*(.+)$`)
)

// ParseWorkbookRemarks 扫描工作簿所有工作表的单元格与表尾脚注，提取走班合并建议、走班备注与基数缺考说明。
func ParseWorkbookRemarks(wb *Workbook, subjects []store.Subject) store.WorkbookRemarks {
	var out store.WorkbookRemarks
	if wb == nil || len(wb.Tables) == 0 {
		return out
	}

	subjMap := make(map[string]string, len(subjectAliases)+len(subjects))
	for label, key := range subjectAliases {
		subjMap[label] = key
	}
	for _, s := range subjects {
		if s.Name != "" && s.Key != "" {
			subjMap[s.Name] = s.Key
		}
	}

	seenMerge := map[string]bool{}
	seenWalking := map[string]bool{}
	seenBaseline := map[string]bool{}

	addMerge := func(subject, leadClass, memberClass, sheet, raw string) {
		lead := normalizeRemarkClassName(leadClass)
		member := normalizeRemarkClassName(memberClass)
		if subject == "" || lead == "" || member == "" || store.ClassNameMatchKey(lead) == store.ClassNameMatchKey(member) {
			return
		}
		key := subject + "\x00" + store.ClassNameMatchKey(lead) + "\x00" + store.ClassNameMatchKey(member)
		if seenMerge[key] {
			return
		}
		seenMerge[key] = true
		out.MergeSuggestions = append(out.MergeSuggestions, store.BaselineMergeSuggestion{
			Subject:         subject,
			LeadClassName:   lead,
			MemberClassName: member,
			SourceSheet:     sheet,
			RawText:         raw,
		})
	}

	scanCell := func(sheet string, rowNum int, cell string) {
		raw := strings.TrimSpace(cell)
		if raw == "" {
			return
		}

		// 1. 走班合并计算脚注（可能同一单元格含多条，按逗号/分号分段后匹配）。
		if strings.Contains(raw, "合并计算") {
			matched := false
			for _, m := range remarkPairMergePattern.FindAllStringSubmatch(raw, -1) {
				matched = true
				subj := subjMap[strings.TrimSpace(m[2])]
				addMerge(subj, m[3], m[1], sheet, raw)
			}
			for _, m := range remarkHeaderMergePattern.FindAllStringSubmatch(raw, -1) {
				matched = true
				subj := subjMap[strings.TrimSpace(m[1])]
				listPart := m[2]
				if idx := strings.IndexAny(listPart, "（("); idx >= 0 {
					listPart = listPart[:idx]
				}
				classes := splitList(listPart)
				if len(classes) >= 2 {
					lead := classes[len(classes)-1]
					for _, member := range classes[:len(classes)-1] {
						addMerge(subj, lead, member, sheet, raw)
					}
				}
			}
			_ = matched
		}

		// 2. 缺失中考/入口基数说明。
		if strings.Contains(raw, "没有中考成绩") || strings.Contains(raw, "缺中考成绩") ||
			strings.Contains(raw, "无中考成绩") || strings.Contains(raw, "没有入口成绩") {
			cls := extractRemarkClassPrefix(raw)
			key := sheet + "\x00" + raw
			if !seenBaseline[key] {
				seenBaseline[key] = true
				out.BaselineNotes = append(out.BaselineNotes, store.WorkbookRemarkNote{
					ClassName:   cls,
					Detail:      raw,
					SourceSheet: sheet,
					SourceRow:   rowNum,
					RawText:     raw,
				})
			}
			return
		}

		// 3. 走班备注（如「卓越走班：物化地4」「542走班：政史地12」）。
		if m := remarkWalkingPattern.FindStringSubmatch(raw); len(m) == 3 {
			cls := normalizeRemarkClassName(m[1])
			detail := strings.TrimSpace(m[2])
			key := sheet + "\x00" + cls + "\x00" + detail
			if !seenWalking[key] {
				seenWalking[key] = true
				out.WalkingNotes = append(out.WalkingNotes, store.WorkbookRemarkNote{
					ClassName:   cls,
					Detail:      detail,
					SourceSheet: sheet,
					SourceRow:   rowNum,
					RawText:     raw,
				})
			}
		}
	}

	for _, table := range wb.Tables {
		scanRows := func(rows []excel.TableRow) {
			for _, row := range rows {
				for _, val := range row.Values {
					scanCell(table.Sheet, row.Number, val)
				}
			}
		}
		scanRows(table.LeadRows)
		for _, h := range table.Headers {
			scanCell(table.Sheet, table.HeaderRow, h)
		}
		scanRows(table.Rows)
	}
	return out
}

func normalizeRemarkClassName(raw string) string {
	s := normalizeClassName(raw)
	for _, prefix := range []string{"备注：", "备注:", "说明：", "说明:"} {
		s = strings.TrimPrefix(s, prefix)
	}
	s = strings.TrimSpace(s)
	if stripped := strings.TrimSuffix(s, "班"); stripped != "" {
		s = stripped
	}
	return s
}

func extractRemarkClassPrefix(raw string) string {
	cleaned := strings.TrimSpace(raw)
	for _, prefix := range []string{"备注：", "备注:", "说明：", "说明:"} {
		cleaned = strings.TrimPrefix(cleaned, prefix)
	}
	cleaned = strings.TrimSpace(cleaned)
	if idx := strings.Index(cleaned, "走班"); idx > 0 {
		return normalizeRemarkClassName(cleaned[:idx])
	}
	return ""
}
