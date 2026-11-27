package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"tally/locales"
)

const (
	// maxNameRunes 是名称类字段（考试名、方案名、合并组名、视图名等）的最大字符数上限。
	maxNameRunes = 80
	// maxDescRunes 是描述、原因类文本字段的最大字符数上限。
	maxDescRunes = 500
	// maxExportFileBaseRunes 是导出文件名主体部分的最大字符数，防止触发 Windows 路径长度上限。
	maxExportFileBaseRunes = 80
)

// validateRuneLength 检查输入字符数是否超过上限，超限时返回本地化错误文案。
func validateRuneLength(value, label string, limit int) string {
	if utf8.RuneCountInString(strings.TrimSpace(value)) > limit {
		return fmt.Sprintf(locales.ValidationNameTooLong(), label, limit)
	}
	return ""
}

// dashOr 在文本为空时统一返回 "-"，避免界面出现空白单元格或孤立占位。
func dashOr(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	return value
}

// pluralCount 按数量选择单数或复数格式化模板，数量本身统一经 formatInt 千位分隔。
func pluralCount(count int, singular, plural string) string {
	if count == 1 {
		return fmt.Sprintf(singular, formatInt(count))
	}
	return fmt.Sprintf(plural, formatInt(count))
}

// sanitizeExportFilename 清洗导出文件名中的非法路径字符，并安全截断过长主体后保留扩展名。
func sanitizeExportFilename(name, fallback string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	replacer := strings.NewReplacer(
		"/", "-", "\\", "-", ":", "-", "*", "-", "?", "",
		"\"", "", "<", "", ">", "", "|", "-", "\n", " ", "\r", " ", "\t", " ",
	)
	base = strings.TrimSpace(replacer.Replace(base))
	for strings.Contains(base, "  ") {
		base = strings.ReplaceAll(base, "  ", " ")
	}
	base = strings.Trim(base, ". ")
	if base == "" {
		return fallback
	}
	runes := []rune(base)
	if len(runes) > maxExportFileBaseRunes {
		base = strings.TrimRight(string(runes[:maxExportFileBaseRunes]), ". -")
	}
	if base == "" {
		return fallback
	}
	if ext == "" {
		ext = filepath.Ext(fallback)
	}
	return base + ext
}

// formatInt 给整数加上千位分隔，年份这类固定编号不要用它。
func formatInt(value int) string {
	return groupDigits(strconv.Itoa(value))
}

// formatCount 给计数类型的无符号整数加上千位分隔。
func formatCount(value int64) string {
	return groupDigits(strconv.FormatInt(value, 10))
}

// formatDecimal 保留固定小数位，用于分数、均分与比值。
func formatDecimal(value float64, places int) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "-"
	}
	return strconv.FormatFloat(value, 'f', places, 64)
}

// formatPercent 把 0 到 1 之间的比值写成保留一位小数的百分数。
func formatPercent(ratio float64) string {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		return "-"
	}
	ratio = max(0, min(1, ratio))
	return formatDecimal(ratio*100, 1) + "%"
}

// formatUnclampedPercent 把任意有限比率写成保留一位小数的百分数，不截断超过 100% 或负值的合理比率。
func formatUnclampedPercent(ratio float64) string {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		return "-"
	}
	return formatDecimal(ratio*100, 1) + "%"
}

// formatScore 把得分格式化为保留一位小数的字符串。
func formatScore(v float64) string {
	return formatDecimal(v, 1)
}

// formatBaselineRatio 把基准比率格式化为保留四位小数的字符串。
func formatBaselineRatio(v float64) string {
	return formatDecimal(v, 4)
}

// formatTargetCount 格式化目标人数：整数不带小数，非整数保留一位小数，整数部分带千位分隔。
func formatTargetCount(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "-"
	}
	rounded := math.Round(v*10) / 10
	if rounded == 0 {
		rounded = 0
	}
	if math.Abs(rounded-math.Round(rounded)) < 1e-9 {
		return groupDigits(strconv.FormatInt(int64(math.Round(rounded)), 10))
	}
	formatted := strconv.FormatFloat(rounded, 'f', 1, 64)
	intPart, decPart, hasDec := strings.Cut(formatted, ".")
	if !hasDec {
		return groupDigits(intPart)
	}
	return groupDigits(intPart) + "." + decPart
}

// formatRank 格式化名次（<= 0 返回 "-"，正数带千位分隔）。
func formatRank(rank int) string {
	if rank <= 0 {
		return "-"
	}
	return formatInt(rank)
}

// formatRankOf 格式化「名次 / 总数」，名次或总数无效时返回 "-"。
func formatRankOf(rank, total int) string {
	if rank <= 0 || total <= 0 {
		return "-"
	}
	return formatInt(rank) + " / " + formatInt(total)
}

// formatBytes 自适应格式化字节大小（B / KB / MB / GB）。
func formatBytes(n int64) string {
	if n < 0 {
		return "-"
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n < kb:
		return fmt.Sprintf("%d B", n)
	case n < mb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	case n < gb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	default:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gb))
	}
}

// formatDateTime 格式化时间戳为本地日期时间（2006-01-02 15:04），零值返回 "-"。
func formatDateTime(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

// formatRatio 把倍数写成带乘号的形式，避免与分数混淆。
func formatRatio(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return "-"
	}
	return formatDecimal(value, 2) + "×"
}

func groupDigits(value string) string {
	sign := ""
	if strings.HasPrefix(value, "-") {
		sign = "-"
		value = value[1:]
	}
	if len(value) <= 3 {
		return sign + value
	}
	first := len(value) % 3
	if first == 0 {
		first = 3
	}
	var b strings.Builder
	b.WriteString(sign)
	b.WriteString(value[:first])
	for index := first; index < len(value); index += 3 {
		b.WriteByte(',')
		b.WriteString(value[index : index+3])
	}
	return b.String()
}
