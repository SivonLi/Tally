package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"tally/locales"
)

func TestErrorLocalization(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{
			input:    "WebDAV 服务器地址不能为空",
			expected: "WebDAV server URL is required",
		},
		{
			input:    "仅允许 HTTPS 或局域网内网 HTTP 连接",
			expected: "Only HTTPS or local network HTTP connections are allowed",
		},
		{
			input:    "创建上传快照失败: permission denied",
			expected: "Failed to create upload snapshot: permission denied",
		},
		{
			input:    "打开校验临时数据库失败: corrupted",
			expected: "Failed to open temporary database for verification: corrupted",
		},
		{
			input:    "下载的数据未通过 SQLite 完整性检查，放弃替换",
			expected: "Downloaded data failed SQLite integrity check, replacement aborted",
		},
		{
			input:    "考试已经存在",
			expected: "Exam already exists",
		},
	}

	// 1. 测试英文环境映射
	t.Run("English locale", func(t *testing.T) {
		ui.NewTester(func() {}, 1, 1)
		i18n.SetLocaleFunc(func() string { return "en" })
		defer i18n.SetLocaleFunc(nil)

		for _, tc := range cases {
			actual := localizeErrorMessage(tc.input)
			if actual != tc.expected {
				t.Errorf("localizeErrorMessage(%q) in English = %q, expected %q", tc.input, actual, tc.expected)
			}
		}

		a := &app{}
		if a.localizeError(errors.New("级已经存在")) != "Cohort already exists" {
			t.Errorf("localizeError failed for Cohort already exists")
		}
		if a.localizeError(nil) != "" {
			t.Errorf("localizeError(nil) should be empty")
		}
	})

	// 2. 测试中文环境原样保留
	t.Run("Chinese locale", func(t *testing.T) {
		ui.NewTester(func() {}, 1, 1)
		i18n.SetLocaleFunc(func() string { return "zh-Hans" })
		defer i18n.SetLocaleFunc(nil)

		for _, tc := range cases {
			actual := localizeErrorMessage(tc.input)
			if actual != tc.input {
				t.Errorf("localizeErrorMessage(%q) in Chinese = %q, expected %q", tc.input, actual, tc.input)
			}
		}
	})
}

func TestSyncAndAnalysisBilingualStrings(t *testing.T) {
	// 验证同步与分析文案在 zh-Hans 与 en 都有合法值
	locales.In("zh-Hans")
	zhReq := locales.In("zh-Hans").SettingsSyncWebDAVURLRequired()
	if !strings.Contains(zhReq, "不能为空") {
		t.Errorf("expected Chinese required message, got %q", zhReq)
	}

	enReq := locales.In("en").SettingsSyncWebDAVURLRequired()
	if !strings.Contains(enReq, "required") {
		t.Errorf("expected English required message, got %q", enReq)
	}

	zhPts := fmt.Sprintf(locales.In("zh-Hans").AnalysisScorePoints(), "95.5")
	if zhPts != "95.5 分" {
		t.Errorf("expected 95.5 分, got %q", zhPts)
	}

	enPts := fmt.Sprintf(locales.In("en").AnalysisScorePoints(), "95.5")
	if enPts != "95.5 pts" {
		t.Errorf("expected 95.5 pts, got %q", enPts)
	}

	zhRemote := locales.In("zh-Hans").SettingsSyncCheckRemote()
	if zhRemote != "检查远端" {
		t.Errorf("expected 检查远端, got %q", zhRemote)
	}

	enRemote := locales.In("en").SettingsSyncCheckRemote()
	if enRemote != "Check remote" {
		t.Errorf("expected Check remote, got %q", enRemote)
	}
}

func TestErrorLocalizationBilingualActionable(t *testing.T) {
	cases := []struct {
		name           string
		input          string
		zhMustContain  []string
		zhMustNotExact string
		enMustContain  []string
		forbidSubstr   string
	}{
		{
			name:          "system plan retire",
			input:         "系统默认考核方案不能停用",
			zhMustContain: []string{"系统默认", "不能停用"},
			enMustContain: []string{"system", "retired"},
		},
		{
			name:          "http 401 strips status code",
			input:         "WebDAV 用户名或密码错误 (401)",
			zhMustContain: []string{"用户名或密码", "请"},
			enMustContain: []string{"username or password", "Check"},
			forbidSubstr:  "401",
		},
		{
			name:          "http 403 strips status code",
			input:         "WebDAV 目录权限不足 (403)",
			zhMustContain: []string{"权限", "请"},
			enMustContain: []string{"permission", "Check"},
			forbidSubstr:  "403",
		},
		{
			name:          "http 404 strips status code",
			input:         "WebDAV 目录或文件不存在 (404)",
			zhMustContain: []string{"不存在", "请"},
			enMustContain: []string{"not found", "Check"},
			forbidSubstr:  "404",
		},
		{
			name:          "http 507 strips status code",
			input:         "WebDAV 服务器空间不足 (507)",
			zhMustContain: []string{"空间不足", "请"},
			enMustContain: []string{"storage", "Free"},
			forbidSubstr:  "507",
		},
		{
			name:          "soffice missing",
			input:         "没有找到 LibreOffice 的 soffice",
			zhMustContain: []string{"LibreOffice", "设置"},
			enMustContain: []string{"LibreOffice", "Settings"},
		},
		{
			name:          "invalid encrypted container",
			input:         "无效的加密容器文件头",
			zhMustContain: []string{"加密", "请"},
			enMustContain: []string{"encrypted", "Check"},
		},
		{
			name:          "missing nonce",
			input:         "缺少数据库文件的 nonce 记录",
			zhMustContain: []string{"校验", "请"},
			enMustContain: []string{"nonce", "sync"},
		},
		{
			name:          "unique student_no",
			input:         "UNIQUE constraint failed: students.cohort_id, students.student_no",
			zhMustContain: []string{"学号", "重复"},
			enMustContain: []string{"student", "already exists"},
		},
		{
			name:          "unique teacher_no",
			input:         "UNIQUE constraint failed: teachers.teacher_no",
			zhMustContain: []string{"工号", "重复"},
			enMustContain: []string{"teacher", "already exists"},
		},
		{
			name:          "unique class name",
			input:         "UNIQUE constraint failed: classes.cohort_id, classes.name",
			zhMustContain: []string{"班级", "重复"},
			enMustContain: []string{"class", "already exists"},
		},
		{
			name:          "incompatible database",
			input:         "检测到不兼容的旧版数据库结构，请新建或重置数据库: 发现旧版表 foo，请新建干净数据库",
			zhMustContain: []string{"旧版数据库", "新建或重置"},
			enMustContain: []string{"incompatible", "database"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ui.NewTester(func() {}, 1, 1)
			i18n.SetLocaleFunc(func() string { return "zh-Hans" })
			defer i18n.SetLocaleFunc(nil)
			zhGot := localizeErrorMessage(tc.input)
			for _, sub := range tc.zhMustContain {
				if !strings.Contains(zhGot, sub) {
					t.Errorf("zh localizeErrorMessage(%q) = %q, missing %q", tc.input, zhGot, sub)
				}
			}
			if tc.forbidSubstr != "" && strings.Contains(zhGot, tc.forbidSubstr) {
				t.Errorf("zh localizeErrorMessage(%q) = %q, must not contain %q", tc.input, zhGot, tc.forbidSubstr)
			}

			i18n.SetLocaleFunc(func() string { return "en" })
			enGot := localizeErrorMessage(tc.input)
			lowerEn := strings.ToLower(enGot)
			for _, sub := range tc.enMustContain {
				if !strings.Contains(lowerEn, strings.ToLower(sub)) {
					t.Errorf("en localizeErrorMessage(%q) = %q, missing %q", tc.input, enGot, sub)
				}
			}
			if tc.forbidSubstr != "" && strings.Contains(enGot, tc.forbidSubstr) {
				t.Errorf("en localizeErrorMessage(%q) = %q, must not contain %q", tc.input, enGot, tc.forbidSubstr)
			}
		})
	}
}
