package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pcmanager/pcmanager-agent/internal/wechat"
)

// MigrationKind 表示支持安全迁移的目录类型。
type MigrationKind string

const (
	MigrateDesktop   MigrationKind = "desktop"
	MigrateDocuments MigrationKind = "documents"
	MigrateWeChat3   MigrationKind = "wechat3"
	MigrateWeChat4   MigrationKind = "wechat4"
)

// MigrationTarget 描述单个可迁移目录的当前状态。
type MigrationTarget struct {
	Key         string        `json:"key"`
	DisplayName string        `json:"displayName"`
	CurrentPath string        `json:"currentPath"`
	FolderName  string        `json:"folderName"`
	Kind        MigrationKind `json:"kind"`
	Exists      bool          `json:"exists"`
}

// ResolveMigrationTargets 探测桌面、我的文档与微信 3.x/4.x 迁移目标。
func ResolveMigrationTargets() []MigrationTarget {
	var out []MigrationTarget
	if p := wechat.UserDesktopDir(); p != "" {
		out = append(out, makeMigrationTarget("Desktop", "桌面", p, "Desktop", MigrateDesktop))
	}
	if p := wechat.UserDocumentsDir(); p != "" {
		out = append(out, makeMigrationTarget("Documents", "我的文档", p, "Documents", MigrateDocuments))
	}
	for _, ins := range wechat.DetectInstalls() {
		folder := "xwechat_files"
		kind := MigrateWeChat4
		if ins.Key == "WeChat3" {
			folder = "WeChat Files"
			kind = MigrateWeChat3
		}
		out = append(out, makeMigrationTarget(ins.Key, ins.DisplayName, ins.DataPath, folder, kind))
	}
	return out
}

func makeMigrationTarget(key, name, currentPath, folderName string, kind MigrationKind) MigrationTarget {
	info, err := os.Stat(currentPath)
	return MigrationTarget{
		Key:         key,
		DisplayName: name,
		CurrentPath: currentPath,
		FolderName:  folderName,
		Kind:        kind,
		Exists:      err == nil && info.IsDir(),
	}
}

// ValidateMigrationPaths 校验迁移路径安全性：禁止原地迁移、禁止迁移至自身子目录、禁止覆盖非空目标目录。
func ValidateMigrationPaths(source, destination string) error {
	if strings.TrimSpace(source) == "" || strings.TrimSpace(destination) == "" {
		return errors.New("源目录与目标目录不能为空")
	}
	absSrc, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	absDst, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	cleanSrc := filepath.Clean(absSrc)
	cleanDst := filepath.Clean(absDst)
	if strings.EqualFold(cleanSrc, cleanDst) {
		return errors.New("目标位置与当前位置相同")
	}
	srcPrefix := strings.ToLower(cleanSrc)
	if !strings.HasSuffix(srcPrefix, string(os.PathSeparator)) {
		srcPrefix += string(os.PathSeparator)
	}
	if strings.HasPrefix(strings.ToLower(cleanDst), srcPrefix) {
		return errors.New("目标位置不能位于源目录内部")
	}
	if entries, err := os.ReadDir(cleanDst); err == nil && len(entries) > 0 {
		return fmt.Errorf("目标目录已存在且非空: %s", cleanDst)
	}
	return nil
}

// MigrateTarget 安全迁移目录：先完整复制并校验文件数 -> 更新 User Shell Folders / 微信配置 -> 可选清理源目录。
func MigrateTarget(
	ctx context.Context,
	target MigrationTarget,
	newBase string,
	deleteSource bool,
	updateConfigFn func(target MigrationTarget, newBase, newPath string) error,
	progress func(BackupProgress),
) (string, error) {
	if !target.Exists {
		return "", fmt.Errorf("源目录不存在: %s", target.CurrentPath)
	}
	if strings.TrimSpace(newBase) == "" {
		return "", errors.New("目标根路径不能为空")
	}
	newPath := filepath.Join(newBase, target.FolderName)
	if err := ValidateMigrationPaths(target.CurrentPath, newPath); err != nil {
		return "", err
	}

	report := func(msg string, pct int) {
		if progress != nil {
			progress(BackupProgress{Message: msg, Percent: pct})
		}
	}

	sourceCount := countDirFiles(target.CurrentPath)
	total := sourceCount
	if total == 0 {
		total = 1
	}
	var processed uint64
	copiedCount, _, err := copyTree(ctx, target.CurrentPath, newPath, true, target.DisplayName, total, &processed, report)
	if err != nil {
		return "", fmt.Errorf("复制迁移文件失败: %w", err)
	}
	if copiedCount < sourceCount {
		return "", fmt.Errorf("迁移校验失败：源 %d 个文件，已复制 %d 个，已保留原目录未改动配置", sourceCount, copiedCount)
	}

	report("正在更新系统/应用目录配置...", 99)
	if updateConfigFn == nil {
		updateConfigFn = applyMigrationConfig
	}
	if err := updateConfigFn(target, newBase, newPath); err != nil {
		return "", fmt.Errorf("更新目录配置失败（新副本已保留在 %s）: %w", newPath, err)
	}

	if deleteSource {
		if err := os.RemoveAll(target.CurrentPath); err != nil {
			return newPath, fmt.Errorf("新目录配置已生效，但清理旧目录失败: %w", err)
		}
	}
	report(target.DisplayName+"迁移完成", 100)
	return newPath, nil
}
