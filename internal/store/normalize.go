package store

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode"
)

// NormalizePersonName 去除姓名首尾空白，并移除汉字之间的内部空格（例如「周  明」->「周明」）。
func NormalizePersonName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	var b strings.Builder
	b.Grow(len(trimmed))
	for i := 0; i < len(runes); {
		if !unicode.IsSpace(runes[i]) {
			b.WriteRune(runes[i])
			i++
			continue
		}
		j := i
		for j < len(runes) && unicode.IsSpace(runes[j]) {
			j++
		}
		prevHan := i > 0 && unicode.Is(unicode.Han, runes[i-1])
		nextHan := j < len(runes) && unicode.Is(unicode.Han, runes[j])
		if prevHan && nextHan {
			i = j
			continue
		}
		for k := i; k < j; k++ {
			b.WriteRune(runes[k])
		}
		i = j
	}
	return b.String()
}

// NormalizeTeacherName 去除教师姓名首尾空白，并移除汉字之间的内部空格（例如「周  明」->「周明」）。
func NormalizeTeacherName(raw string) string {
	return NormalizePersonName(raw)
}

var classKeyReplacer = strings.NewReplacer(
	"（", "(",
	"）", ")",
	"　", "",
	" ", "",
	"０", "0",
	"１", "1",
	"２", "2",
	"３", "3",
	"４", "4",
	"５", "5",
	"６", "6",
	"７", "7",
	"８", "8",
	"９", "9",
)

// NormalizeRosterClassName 规范化任课表或分班表中的行政班名称，剥离末尾「走班」标记（如「517走班」->「517」，「卓越走班」->「卓越」），
// 并返回该班级是否携带走班标识。纯「走班」字样保留原样不清空。
func NormalizeRosterClassName(raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", false
	}
	if stripped := strings.TrimSuffix(cleaned, "走班"); stripped != cleaned && strings.TrimSpace(stripped) != "" {
		return strings.TrimSpace(stripped), true
	}
	return cleaned, false
}

// ClassNameMatchKey 返回用于班级查重与匹配的规范化键（统一全半角括号与空格并去除末尾「走班」与「班」字）。
// 仅用于查找匹配，不改变 classes.name 保存的原始展示名称。
func ClassNameMatchKey(name string) string {
	cleaned := classKeyReplacer.Replace(strings.TrimSpace(name))
	if cleaned == "" {
		return ""
	}
	if stripped := strings.TrimSuffix(cleaned, "走班"); stripped != cleaned && stripped != "" {
		cleaned = stripped
	}
	if stripped := strings.TrimSuffix(cleaned, "班"); stripped != "" {
		return stripped
	}
	return cleaned
}

func lookupClassID(classMap map[string]int64, rawName string) int64 {
	if len(classMap) == 0 {
		return 0
	}
	norm := normalizeClassName(rawName)
	if norm == "" {
		return 0
	}
	if id := classMap[norm]; id > 0 {
		return id
	}
	if key := ClassNameMatchKey(norm); key != "" {
		if id := classMap[key]; id > 0 {
			return id
		}
	}
	return 0
}

func parseAliasesJSON(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var items []string
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil
	}
	return cleanAliases(items)
}

func encodeAliasesJSON(aliases []string) string {
	cleaned := cleanAliases(aliases)
	if len(cleaned) == 0 {
		return "[]"
	}
	raw, err := json.Marshal(cleaned)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func cleanAliases(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		norm := NormalizeTeacherName(item)
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func mergeAliases(existing, added []string) []string {
	if len(existing) == 0 && len(added) == 0 {
		return nil
	}
	combined := make([]string, 0, len(existing)+len(added))
	combined = append(combined, existing...)
	combined = append(combined, added...)
	return cleanAliases(combined)
}
