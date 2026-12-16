package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// BackupInfo 描述一个本地备份。
type BackupInfo struct {
	Name      string
	Path      string
	CreatedAt time.Time
	Size      int64
}

const backupLimit = 20

// BackupBeforeOpen 在打开数据库前复制现有数据库与原始文件，保留最近二十份备份。
func BackupBeforeOpen(root string) (string, error) {
	if root == "" || root == "." {
		return "", nil
	}
	database := filepath.Join(root, "tally.db")
	info, err := os.Stat(database)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if info.Size() == 0 {
		return "", nil
	}
	return CreateBackup(root)
}

// CreateBackup 复制数据库与原始文件目录，返回备份目录。
func CreateBackup(root string) (string, error) {
	database := filepath.Join(root, "tally.db")
	info, err := os.Stat(database)
	if err != nil {
		return "", err
	}
	if info.Size() == 0 {
		return "", fmt.Errorf("数据库文件为空")
	}
	name := time.Now().UTC().Format("20060102-150405.000000000")
	dir := filepath.Join(root, "backups", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := copyFile(database, filepath.Join(dir, "tally.db"), info.Mode().Perm()); err != nil {
		return "", err
	}
	files := filepath.Join(root, "files")
	if stat, err := os.Stat(files); err == nil && stat.IsDir() {
		if err := copyDir(files, filepath.Join(dir, "files")); err != nil {
			return "", err
		}
	}
	if err := pruneBackups(root); err != nil {
		return "", err
	}
	return dir, nil
}

// ListBackups 返回从新到旧的备份。
func ListBackups(root string) ([]BackupInfo, error) {
	entries, err := os.ReadDir(filepath.Join(root, "backups"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	backups := make([]BackupInfo, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, "backups", entry.Name())
		info, err := os.Stat(filepath.Join(dir, "tally.db"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		created := info.ModTime()
		if parsed, err := time.Parse("20060102-150405.000000000", entry.Name()); err == nil {
			created = parsed.UTC()
		}
		backups = append(backups, BackupInfo{
			Name:      entry.Name(),
			Path:      dir,
			CreatedAt: created,
			Size:      info.Size(),
		})
	}
	sort.Slice(backups, func(i, j int) bool {
		return backups[i].CreatedAt.After(backups[j].CreatedAt)
	})
	return backups, nil
}

// RestoreBackup 用备份替换当前数据库与原始文件。调用前必须关闭数据库连接。
func RestoreBackup(root, name string) error {
	return restoreBackup(root, name, true)
}

func restoreBackup(root, name string, keepCurrent bool) error {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("备份名称不正确")
	}
	dir := filepath.Join(root, "backups", name)
	source := filepath.Join(dir, "tally.db")
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	current := filepath.Join(root, "tally.db")
	if keepCurrent {
		if _, err := os.Stat(current); err == nil {
			if _, err := CreateBackup(root); err != nil {
				return err
			}
		}
	}
	temp := current + ".restore"
	if err := copyFile(source, temp, info.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Remove(current); err != nil && !errors.Is(err, fs.ErrNotExist) {
		os.Remove(temp)
		return err
	}
	removeSQLiteSidecars(current)
	if err := os.Rename(temp, current); err != nil {
		return err
	}
	files := filepath.Join(root, "files")
	if stat, err := os.Stat(filepath.Join(dir, "files")); err == nil && stat.IsDir() {
		if err := os.RemoveAll(files); err != nil {
			return err
		}
		if err := copyDir(filepath.Join(dir, "files"), files); err != nil {
			return err
		}
	}
	return nil
}

func pruneBackups(root string) error {
	backups, err := ListBackups(root)
	if err != nil {
		return err
	}
	for index := backupLimit; index < len(backups); index++ {
		if err := os.RemoveAll(backups[index].Path); err != nil {
			return err
		}
	}
	return nil
}

func copyDir(source, target string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0o755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return copyFile(path, destination, info.Mode().Perm())
	})
}

func copyFile(source, target string, mode fs.FileMode) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		return err
	}
	if err := output.Sync(); err != nil {
		output.Close()
		return err
	}
	return output.Close()
}

func removeSQLiteSidecars(dbPath string) {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if err := os.Remove(dbPath + suffix); err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
	}
}

// ExportDatabase 将当前数据库以一致性快照导出到指定文件路径。
func (s *Store) ExportDatabase(ctx context.Context, dstPath string) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("数据库尚未打开")
	}
	dstPath = strings.TrimSpace(dstPath)
	if dstPath == "" {
		return fmt.Errorf("导出路径不能为空")
	}
	srcPath := filepath.Join(s.rootDir, "tally.db")
	info, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("读取当前数据库文件失败: %w", err)
	}
	// 先触发 WAL 刷盘（若当前为 WAL 模式），确保导出的单文件包含全部最新提交。
	if _, cpErr := s.db.Query(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); cpErr != nil && !strings.Contains(cpErr.Error(), "authorization denied") {
		return fmt.Errorf("刷新数据库日志失败: %w", cpErr)
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return fmt.Errorf("创建导出目录失败: %w", err)
	}
	tmpPath := fmt.Sprintf("%s.export.%d.tmp", dstPath, time.Now().UTC().UnixNano())
	if err := copyFile(srcPath, tmpPath, info.Mode().Perm()); err != nil {
		return fmt.Errorf("复制数据库快照失败: %w", err)
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			return fmt.Errorf("写入导出文件失败: %w（清理临时文件失败: %v）", err, rmErr)
		}
		return fmt.Errorf("写入导出文件失败: %w", err)
	}
	return nil
}

// ValidateDatabaseFile 校验外部 SQLite 文件是否为健康且版本兼容的 Tally 数据库。
func ValidateDatabaseFile(ctx context.Context, srcPath string) (retErr error) {
	srcPath = strings.TrimSpace(srcPath)
	if srcPath == "" {
		return fmt.Errorf("请选择有效的数据库文件")
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("无法读取数据库文件: %w", err)
	}
	if info.IsDir() || info.Size() < 100 {
		return fmt.Errorf("文件不是有效的 SQLite 数据库")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("无法打开数据库文件: %w", err)
	}
	header := make([]byte, 16)
	_, readErr := io.ReadFull(f, header)
	closeErr := f.Close()
	if readErr != nil {
		return fmt.Errorf("读取数据库文件头失败: %w", readErr)
	}
	if closeErr != nil {
		return fmt.Errorf("关闭数据库文件失败: %w", closeErr)
	}
	if !bytes.Equal(header, []byte("SQLite format 3\x00")) {
		return fmt.Errorf("文件不是有效的 SQLite 数据库")
	}
	db, err := sqlite.Open(ctx, srcPath, sqlite.OpenOptions{})
	if err != nil {
		return fmt.Errorf("无法解析 SQLite 数据库: %w", err)
	}
	defer func() {
		if cErr := db.Close(); cErr != nil && retErr == nil {
			retErr = fmt.Errorf("关闭待校验数据库失败: %w", cErr)
		}
	}()
	checkRows, err := db.Query(ctx, `PRAGMA quick_check`)
	if err != nil {
		return fmt.Errorf("数据库完整性校验失败: %w", err)
	}
	if len(checkRows.Values) == 0 || !strings.EqualFold(stringValue(checkRows.Values[0][0]), "ok") {
		return fmt.Errorf("数据库文件已损坏，未通过完整性校验")
	}
	tableRows, err := db.Query(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return fmt.Errorf("检查数据库表结构失败: %w", err)
	}
	tables := make(map[string]bool, len(tableRows.Values))
	for _, row := range tableRows.Values {
		tables[stringValue(row[0])] = true
	}
	for _, required := range []string{"schema_migrations", "subjects", "cohorts", "exams"} {
		if !tables[required] {
			return fmt.Errorf("不是有效的 Tally 数据库文件（缺少核心表 %s）", required)
		}
	}
	verRows, err := db.Query(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("读取数据库版本失败: %w", err)
	}
	if len(verRows.Values) == 0 || int(intValue(verRows.Values[0][0])) != SchemaVersion {
		return ErrIncompatibleDatabase
	}
	return nil
}

// ReplaceDatabase 在自动备份当前数据库后，用外部已校验数据库原子替换本地 tally.db。
// 调用前必须先关闭当前数据库连接。
func ReplaceDatabase(root, srcPath string) error {
	if root == "" || root == "." {
		return fmt.Errorf("数据目录无效")
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	current := filepath.Join(root, "tally.db")
	if _, err := os.Stat(current); err == nil {
		if _, err := CreateBackup(root); err != nil {
			return fmt.Errorf("导入前创建安全备份失败: %w", err)
		}
	}
	temp := current + ".import"
	if err := copyFile(srcPath, temp, info.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Remove(current); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if rmErr := os.Remove(temp); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			return fmt.Errorf("%w（清理临时文件失败: %v）", err, rmErr)
		}
		return err
	}
	removeSQLiteSidecars(current)
	if err := os.Rename(temp, current); err != nil {
		return err
	}
	return nil
}

// ResetDatabase 在自动创建一份安全备份后清空本地数据库文件，随后由 Open 重新初始化干净数据库。
// 调用前必须先关闭当前数据库连接。
func ResetDatabase(root string) error {
	if root == "" || root == "." {
		return fmt.Errorf("数据目录无效")
	}
	current := filepath.Join(root, "tally.db")
	if _, err := os.Stat(current); err == nil {
		if _, err := CreateBackup(root); err != nil {
			return fmt.Errorf("重置前创建安全备份失败: %w", err)
		}
	}
	if err := os.Remove(current); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	removeSQLiteSidecars(current)
	filesDir := filepath.Join(root, "files")
	if err := os.RemoveAll(filesDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
