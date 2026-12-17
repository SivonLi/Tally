package store

import (
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// ClassTrackRank 返回班级选科类别的排序权重：物理类最前，历史类其次，未分科或其他最后。
func ClassTrackRank(track string) int {
	switch strings.ToLower(strings.TrimSpace(track)) {
	case "physics", "物理", "物理类", "理", "理科":
		return 0
	case "history", "历史", "历史类", "文", "文科":
		return 1
	default:
		return 2
	}
}

// ClassTypeRank 返回班型的排序权重：小班 -> 精英（含精英重点）-> 重点 -> 普通/平行 -> 其他。
func ClassTypeRank(classType string) int {
	label := strings.TrimSpace(classType)
	if label == "" {
		return 4
	}
	switch {
	case strings.Contains(label, "小班"):
		return 0
	case strings.Contains(label, "精英"):
		return 1
	case strings.Contains(label, "重点"):
		return 2
	case strings.Contains(label, "普通") || strings.Contains(label, "平行"):
		return 3
	default:
		return 4
	}
}

// CompareClassOrder 比较两个班级的展示顺序：
// 先按选科类别（物理类优先，历史类其次），再按班型（小班 -> 精英/重点 -> 普通/平行 -> 其他），
// 最后按班名中的自然数字顺序与名称、ID 升序排列。
func CompareClassOrder(trackA, typeA, nameA string, idA int64, trackB, typeB, nameB string, idB int64) int {
	if ra, rb := ClassTrackRank(trackA), ClassTrackRank(trackB); ra != rb {
		if ra < rb {
			return -1
		}
		return 1
	}
	if ta, tb := ClassTypeRank(typeA), ClassTypeRank(typeB); ta != tb {
		if ta < tb {
			return -1
		}
		return 1
	}
	if cmp := compareNaturalText(nameA, nameB); cmp != 0 {
		return cmp
	}
	if idA < idB {
		return -1
	}
	if idA > idB {
		return 1
	}
	return 0
}

// SortSchoolClasses 按全应用统一规则对班级列表排序。
func SortSchoolClasses(classes []SchoolClass) {
	sort.SliceStable(classes, func(i, j int) bool {
		return CompareClassOrder(
			classes[i].TrackHint, classes[i].ClassType, classes[i].Name, classes[i].ID,
			classes[j].TrackHint, classes[j].ClassType, classes[j].Name, classes[j].ID,
		) < 0
	})
}

func compareNaturalText(a, b string) int {
	na, hasA := firstIntegerInText(a)
	nb, hasB := firstIntegerInText(b)
	if hasA && hasB && na != nb {
		if na < nb {
			return -1
		}
		return 1
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func firstIntegerInText(text string) (int, bool) {
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		if !unicode.IsDigit(runes[i]) {
			continue
		}
		j := i + 1
		for j < len(runes) && unicode.IsDigit(runes[j]) {
			j++
		}
		v, err := strconv.Atoi(string(runes[i:j]))
		if err == nil {
			return v, true
		}
		i = j
	}
	return 0, false
}
