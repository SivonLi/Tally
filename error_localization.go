package main

import (
	"strings"

	"github.com/egoist/mygo/i18n"
)

var internalErrorMap = map[string]string{
	"WebDAV 服务器地址不能为空":              "WebDAV server URL is required",
	"URL 必须使用 https 或 http 协议":      "URL must use https or http protocol",
	"仅允许 HTTPS 或局域网内网 HTTP 连接":      "Only HTTPS or local network HTTP connections are allowed",
	"WebDAV 用户名或密码错误 (401)":         "WebDAV username or password error (401)",
	"WebDAV 目录权限不足 (403)":           "WebDAV directory access denied (403)",
	"WebDAV 目录或文件不存在 (404)":         "WebDAV directory or file not found (404)",
	"WebDAV 服务器空间不足 (507)":          "WebDAV server insufficient storage (507)",
	"不支持的数据包格式版本":                   "Unsupported package format version",
	"不支持的加密版本或算法":                   "Unsupported encryption version or algorithm",
	"加密密码不能为空":                      "Encryption password cannot be empty",
	"开启加密时同步密码不能为空":                 "Sync password cannot be empty when encryption is enabled",
	"远端数据包已加密，请输入同步密码":              "Remote package is encrypted, please enter sync password",
	"数据包解密失败，请检查同步密码是否正确":           "Failed to decrypt package, please check if sync password is correct",
	"远端数据包哈希与 latest.json 记录不匹配":    "Remote package hash does not match latest.json record",
	"远端数据包校验哈希不匹配，已自动回滚删除":          "Remote package verification hash mismatch, rolled back and deleted",
	"明文哈希校验不匹配":                     "Plaintext hash verification mismatch",
	"数据包缺少数据库文件":                    "Package missing database file",
	"下载的数据未通过 SQLite 完整性检查，放弃替换":    "Downloaded data failed SQLite integrity check, replacement aborted",
	"本次考核还没有核算结果":                   "This assessment does not have calculation results yet",
	"此导入之后还有新的导入，不能撤销":              "There are newer imports after this import, cannot undo",
	"只有基础数据导入可以撤销":                  "Only foundational data imports can be undone",
	"导入存在阻断问题":                      "Import contains blocking issues",
	"该文件已经导入过这类数据":                  "This file has already been imported for this data kind",
	"级已经存在":                         "Cohort already exists",
	"考试已经存在":                        "Exam already exists",
	"考试没有这个级":                       "Exam does not include this cohort",
	"记录不存在":                         "Record does not exist",
	"不参与的原因不能为空":                    "Reason for non-participation cannot be empty",
	"个人得分的权重为零":                     "Personal score weight is zero",
	"参评统计组数量必须大于零":                  "Number of participating stat groups must be greater than zero",
	"报名名单缺少选科类别":                    "Roster is missing track selection",
	"入学年份超出允许范围":                    "Enrollment year is out of allowed range",
	"学年写法无法解析":                      "Academic year format cannot be parsed",
	"年级阶段无法识别":                      "Grade stage cannot be recognized",
	"没有找到 LibreOffice 的 soffice":    "LibreOffice soffice executable not found",
	"salt 不能为空":                     "Salt cannot be empty",
	"缺少数据库文件的 nonce 记录":             "Missing database file nonce record",
	"无效的 nonce 记录":                  "Invalid nonce record",
	"无效的加密容器文件头":                    "Invalid encrypted container header",
	"无效的加密盐值":                       "Invalid encryption salt",
	"系统默认考核方案不能停用":                  "System default assessment plan cannot be retired. Duplicate it to create a custom plan instead.",
	"system plan cannot be retired": "System default assessment plan cannot be retired. Duplicate it to create a custom plan instead.",
	"缺少必须的列":                        "Missing required columns",
	"该考核以结果归档方式导入，只读保存，不能试算或重新计算":     "This assessment was imported as archived results (read-only) and cannot be trial-run or recalculated",
	"部分学科的参评统计组数已发生变化，已微调的分档边界需要复核确认": "Participating group counts changed for some subjects; adjusted boundaries require review",
	"分档边界微调的学科不能为空":                   "Subject for boundary override cannot be empty",
	"牵头班和成员班不能为同一个班级":                 "Lead class and member class cannot be the same",
	"牵头班或成员班不属于当前年级阶段":                "Lead or member class does not belong to this cohort stage",
	"学科不能为空":      "Subject is required",
	"牵头班和成员班不能为空": "Lead class and member class are required",
}

var internalErrorPrefixMap = []struct {
	prefix      string
	replacement string
}{
	{"创建上传快照失败: ", "Failed to create upload snapshot: "},
	{"读取快照数据失败: ", "Failed to read snapshot data: "},
	{"打开校验临时数据库失败: ", "Failed to open temporary database for verification: "},
	{"备份当前数据库失败: ", "Failed to backup current database: "},
	{"上传临时指针文件失败: ", "Failed to upload temporary pointer file: "},
	{"上传原始文件 ", "Failed to upload original file "},
	{"上传数据包失败: ", "Failed to upload package: "},
	{"上传文件失败，状态码: ", "Failed to upload file, status code: "},
	{"下载文件失败，状态码: ", "Failed to download file, status code: "},
	{"下载远端数据包失败: ", "Failed to download remote package: "},
	{"创建数据包失败: ", "Failed to create package: "},
	{"创建请求失败: ", "Failed to create request: "},
	{"删除文件失败，状态码: ", "Failed to delete file, status code: "},
	{"加密数据库快照失败: ", "Failed to encrypt database snapshot: "},
	{"加密原始文件 ", "Failed to encrypt original file "},
	{"保存导出文件: ", "Save export file: "},
	{"创建导出目录: ", "Create export directory: "},
	{"创建转换目录: ", "Create conversion directory: "},
	{"创建独立配置目录: ", "Create independent config directory: "},
	{"入口成绩数据集写入失败", "Failed to write baseline dataset"},
}

// bilingualErrorMap 将底层工程报错在中文与英文下均映射为「原因 + 下一步操作」的可读提示。
type bilingualErrorText struct {
	zh string
	en string
}

var bilingualExactErrorMap = map[string]bilingualErrorText{
	"系统默认考核方案不能停用": {
		zh: "系统默认考核方案不能停用；如需调整规则，请先复制并新建考核方案。",
		en: "System default assessment plan cannot be retired. Duplicate it to create a custom plan instead.",
	},
	"system plan cannot be retired": {
		zh: "系统默认考核方案不能停用；如需调整规则，请先复制并新建考核方案。",
		en: "System default assessment plan cannot be retired. Duplicate it to create a custom plan instead.",
	},
	"WebDAV 用户名或密码错误 (401)": {
		zh: "WebDAV 用户名或密码不正确，请检查账号凭证后重试。",
		en: "WebDAV username or password is incorrect. Check your credentials and try again.",
	},
	"WebDAV 目录权限不足 (403)": {
		zh: "WebDAV 目录没有读写权限，请检查服务器目录授权后重试。",
		en: "WebDAV directory permission denied. Check folder permissions on the server and try again.",
	},
	"WebDAV 目录或文件不存在 (404)": {
		zh: "WebDAV 远端目录或文件不存在，请检查同步路径配置。",
		en: "WebDAV directory or file not found. Check the remote sync path in Settings.",
	},
	"WebDAV 服务器空间不足 (507)": {
		zh: "WebDAV 服务器存储空间不足，请清理远端空间后重试。",
		en: "WebDAV server storage is full. Free up space on the server and try again.",
	},
	"没有找到 LibreOffice 的 soffice": {
		zh: "未找到 LibreOffice（soffice），请在「设置 - 数据与备份」中安装或指定路径后重试。",
		en: "LibreOffice (soffice) was not found. Install LibreOffice or set its path in Settings.",
	},
	"salt 不能为空": {
		zh: "同步加密参数（盐值）缺失，请重新执行一次完整同步上传。",
		en: "Encryption salt is missing. Run a full sync upload again.",
	},
	"无效的加密盐值": {
		zh: "同步加密参数（盐值）无效，请检查同步包或重新上传完整备份。",
		en: "Encryption salt is invalid. Check the sync package or re-upload a clean backup.",
	},
	"缺少数据库文件的 nonce 记录": {
		zh: "同步数据包缺少有效的加密校验记录，请重新上传完整数据包后再试。",
		en: "Sync package is missing a valid nonce record. Re-upload the package and try again.",
	},
	"无效的 nonce 记录": {
		zh: "同步数据包的加密校验记录已损坏，请重新上传完整数据包后再试。",
		en: "Sync package nonce record is invalid or corrupted. Re-upload the package and try again.",
	},
	"无效的加密容器文件头": {
		zh: "远端加密数据包格式已损坏，请检查同步密码或重新上传完整备份。",
		en: "Encrypted package header is invalid or corrupted. Check your sync password or re-upload a clean backup.",
	},
	"远端数据包哈希与 latest.json 记录不匹配": {
		zh: "远端数据包校验哈希不匹配，文件可能未上传完整，请重新上传后再试。",
		en: "Remote sync package hash does not match the manifest. Re-upload the package and try again.",
	},
	"远端数据包校验哈希不匹配，已自动回滚删除": {
		zh: "远端数据包校验哈希不匹配且已回滚删除，请重新同步后再试。",
		en: "Remote sync package hash mismatch detected and rolled back. Retry sync.",
	},
	"明文哈希校验不匹配": {
		zh: "数据包解密后完整性校验未通过，请确认同步密码或重新上传备份。",
		en: "Decrypted package plaintext hash mismatch. Verify your sync password or re-upload the backup.",
	},
}

func pickLocaleErrorText(isZh bool, pair bilingualErrorText) string {
	if isZh {
		return pair.zh
	}
	return pair.en
}

// localizeErrorMessage maps internal error text to the current locale.
// 无论中英文环境，均将底层工程报错映射为「原因 + 下一步操作」的友好提示。
func localizeErrorMessage(msg string) string {
	if msg == "" {
		return ""
	}
	loc := i18n.Locale()
	isZh := strings.HasPrefix(loc, "zh")

	if pair, ok := bilingualExactErrorMap[msg]; ok {
		return pickLocaleErrorText(isZh, pair)
	}
	if strings.HasPrefix(msg, "检测到不兼容的旧版数据库结构") {
		return pickLocaleErrorText(isZh, bilingualErrorText{
			zh: "检测到不兼容的旧版数据库结构，请在「设置 - 数据与备份」中新建或重置数据库。",
			en: "Incompatible legacy database schema detected. Create or reset the database in Settings.",
		})
	}
	if strings.Contains(msg, "UNIQUE constraint failed") {
		switch {
		case strings.Contains(msg, "student_no"):
			return pickLocaleErrorText(isZh, bilingualErrorText{
				zh: "学号已存在，存在重复学号记录，请检查名单后重新导入。",
				en: "Duplicate student ID already exists. Check the roster for duplicate student numbers and try again.",
			})
		case strings.Contains(msg, "teacher_no"):
			return pickLocaleErrorText(isZh, bilingualErrorText{
				zh: "工号已存在，存在重复工号记录，请检查教师信息后重试。",
				en: "Duplicate teacher ID already exists. Check teacher records and try again.",
			})
		case strings.Contains(msg, "classes."):
			return pickLocaleErrorText(isZh, bilingualErrorText{
				zh: "班级名称已存在，存在重复班级记录，请修改班级名称后重试。",
				en: "Class name already exists. Use a unique class name and try again.",
			})
		default:
			return pickLocaleErrorText(isZh, bilingualErrorText{
				zh: "存在重复的唯一记录，请检查编号或名称是否重复后重试。",
				en: "A duplicate record already exists. Check for conflicting IDs or names and try again.",
			})
		}
	}
	if strings.Contains(msg, "缺少有效的 nonce 记录") {
		return pickLocaleErrorText(isZh, bilingualErrorText{
			zh: "同步数据包缺少有效的加密校验记录，请重新上传完整数据包后再试。",
			en: "Sync package is missing a valid nonce record. Re-upload the package and try again.",
		})
	}
	if strings.Contains(msg, "SQLite 完整性检查") && isZh {
		return msg
	}

	if isZh {
		return msg
	}
	// English / other locales
	if translated, ok := internalErrorMap[msg]; ok {
		return translated
	}
	for _, rule := range internalErrorPrefixMap {
		if strings.HasPrefix(msg, rule.prefix) {
			rest := strings.TrimPrefix(msg, rule.prefix)
			return rule.replacement + rest
		}
	}
	return msg
}

func (a *app) localizeError(err error) string {
	if err == nil {
		return ""
	}
	return localizeErrorMessage(err.Error())
}
