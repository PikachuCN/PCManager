package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-agent/internal/wechat"
)

const (
	BackupFolderName = "PCManager_Backup"
	ManifestFileName = "manifest.json"
)

// BackupTarget 表示单个可备份的数据目录（桌面/文档/微信 3.x/微信 4.x/企业微信）。
type BackupTarget struct {
	Key         string `json:"key"`
	DisplayName string `json:"displayName"`
	SourcePath  string `json:"sourcePath"`
	Exists      bool   `json:"exists"`
}

// BackupManifestItem 记录单目录备份校验摘要。
type BackupManifestItem struct {
	Key         string `json:"key"`
	DisplayName string `json:"displayName"`
	SourcePath  string `json:"sourcePath"`
	FileCount   uint64 `json:"fileCount"`
	TotalBytes  uint64 `json:"totalBytes"`
}

// BackupManifest 写入每次自包含备份根目录的 manifest.json。
type BackupManifest struct {
	MachineName  string               `json:"machineName"`
	UserName     string               `json:"userName"`
	CreatedAt    string               `json:"createdAt"`
	LogicalBytes uint64               `json:"logicalBytes"`
	Items        []BackupManifestItem `json:"items"`
}

// TargetAnalysis 记录单个目标目录的体积与文件数预估。
type TargetAnalysis struct {
	Key          string `json:"key"`
	DisplayName  string `json:"displayName"`
	LogicalBytes uint64 `json:"logicalBytes"`
	FileCount    uint64 `json:"fileCount"`
}

// AnalysisResult 包含完整复制展开后的逻辑体积与硬链接物理去重体积对比。
type AnalysisResult struct {
	Paths             []TargetAnalysis `json:"paths"`
	TotalLogicalBytes uint64           `json:"totalLogicalBytes"`
	UniqueBytes       uint64           `json:"uniqueBytes"`
	SharedBytes       uint64           `json:"sharedBytes"`
	HardlinkedFiles   uint64           `json:"hardlinkedFiles"`
}

// ExistingBackup 表示目标盘上已存在的一次完整备份。
type ExistingBackup struct {
	Name     string         `json:"name"`
	FullPath string         `json:"fullPath"`
	Manifest BackupManifest `json:"manifest"`
}

// DriveCandidate 表示目标盘候选信息。
type DriveCandidate struct {
	Root        string `json:"root"`
	Label       string `json:"label"`
	DriveType   string `json:"driveType"`
	IsRemovable bool   `json:"isRemovable"`
	FileSystem  string `json:"fileSystem"`
	FreeBytes   uint64 `json:"freeBytes"`
	TotalBytes  uint64 `json:"totalBytes"`
}

// BackupProgress 上报备份/还原进度。
type BackupProgress struct {
	Message string
	Percent int
}

// ResolveBackupTargets 探测本机桌面、文档、微信 3.x/4.x 与企业微信备份目标。
func ResolveBackupTargets() []BackupTarget {
	var targets []BackupTarget
	if p := wechat.UserDesktopDir(); p != "" {
		targets = append(targets, makeBackupTarget("Desktop", "桌面", p))
	}
	if p := wechat.UserDocumentsDir(); p != "" {
		targets = append(targets, makeBackupTarget("Documents", "我的文档", p))
	}
	for _, ins := range wechat.DetectInstalls() {
		targets = append(targets, makeBackupTarget(ins.Key, ins.DisplayName, ins.DataPath))
	}
	if p := wechat.DetectWXWork(); p != "" {
		targets = append(targets, makeBackupTarget("WXWork", "企业微信", p))
	}
	return targets
}

func makeBackupTarget(key, name, path string) BackupTarget {
	info, err := os.Stat(path)
	return BackupTarget{
		Key:         key,
		DisplayName: name,
		SourcePath:  path,
		Exists:      err == nil && info.IsDir(),
	}
}

// AnalyzeTargets 统计目标集合的逻辑大小、唯一物理大小及硬链接展开量（保证 exFAT/U盘完整备份空间预估准确）。
func AnalyzeTargets(ctx context.Context, targets []BackupTarget, progress func(string)) AnalysisResult {
	var res AnalysisResult
	type idKey struct {
		vol uint32
		idx uint64
	}
	seen := make(map[idKey]struct{})
	var totalFiles uint64

	for _, t := range targets {
		if !t.Exists {
			continue
		}
		var dirBytes, dirFiles uint64
		_ = filepath.WalkDir(t.SourcePath, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || d.IsDir() {
				return nil
			}
			info, statErr := d.Info()
			if statErr != nil {
				return nil
			}
			sz := uint64(info.Size())
			dirBytes += sz
			res.TotalLogicalBytes += sz

			if ident, ok := queryFileIdentity(path); ok {
				if ident.links > 1 {
					res.HardlinkedFiles++
				}
				k := idKey{vol: ident.volumeSerial, idx: ident.fileIndex}
				if _, exists := seen[k]; !exists {
					seen[k] = struct{}{}
					res.UniqueBytes += sz
				} else {
					res.SharedBytes += sz
				}
			} else {
				res.UniqueBytes += sz
			}

			dirFiles++
			totalFiles++
			if progress != nil && totalFiles%500 == 0 {
				progress(fmt.Sprintf("正在分析 %s：已扫描 %d 个文件 (%s)", t.DisplayName, totalFiles, FormatBytes(res.TotalLogicalBytes)))
			}
			return nil
		})
		res.Paths = append(res.Paths, TargetAnalysis{
			Key:          t.Key,
			DisplayName:  t.DisplayName,
			LogicalBytes: dirBytes,
			FileCount:    dirFiles,
		})
	}
	if progress != nil {
		progress(fmt.Sprintf("空间预估完成：完整复制需 %s（唯一物理 %s，含 %d 个硬链接文件）",
			FormatBytes(res.TotalLogicalBytes), FormatBytes(res.UniqueBytes), res.HardlinkedFiles))
	}
	return res
}

// BackupTargets 执行完整自包含复制备份（绝不创建硬链接，保证 U 盘可跨机独立还原），
// 写入 manifest.json 并执行 Retention 旧份清理（默认 retention=1）。
func BackupTargets(
	ctx context.Context,
	targets []BackupTarget,
	destinationRoot string,
	retention int,
	progress func(BackupProgress),
) (string, *BackupManifest, error) {
	if strings.TrimSpace(destinationRoot) == "" {
		return "", nil, errors.New("备份目标目录不能为空")
	}
	if retention <= 0 {
		retention = 1
	}
	var valid []BackupTarget
	for _, t := range targets {
		if t.Exists {
			valid = append(valid, t)
		}
	}
	if len(valid) == 0 {
		return "", nil, errors.New("没有可备份的有效目录")
	}

	report := func(msg string, pct int) {
		if progress != nil {
			progress(BackupProgress{Message: msg, Percent: pct})
		}
	}

	report("正在统计待备份文件数...", 0)
	var totalFiles uint64
	for _, t := range valid {
		totalFiles += countDirFiles(t.SourcePath)
	}
	if totalFiles == 0 {
		totalFiles = 1
	}

	machine, _ := os.Hostname()
	if machine == "" {
		machine = "PC"
	}
	user := os.Getenv("USERNAME")
	backupDir := filepath.Join(
		destinationRoot,
		BackupFolderName,
		fmt.Sprintf("%s_%s", sanitizeFileName(machine), time.Now().Format("20060102_150405")),
	)
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", nil, fmt.Errorf("创建备份目录失败: %w", err)
	}

	manifest := &BackupManifest{
		MachineName: machine,
		UserName:    user,
		CreatedAt:   time.Now().Format("2006-01-02 15:04:05"),
	}
	var processed uint64
	for _, item := range valid {
		dst := filepath.Join(backupDir, item.Key)
		cnt, bytesCopied, err := copyTree(ctx, item.SourcePath, dst, true, item.DisplayName, totalFiles, &processed, report)
		if err != nil {
			return "", nil, err
		}
		manifest.LogicalBytes += bytesCopied
		manifest.Items = append(manifest.Items, BackupManifestItem{
			Key:         item.Key,
			DisplayName: item.DisplayName,
			SourcePath:  item.SourcePath,
			FileCount:   cnt,
			TotalBytes:  bytesCopied,
		})
	}

	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(filepath.Join(backupDir, ManifestFileName), raw, 0o644); err != nil {
		return "", nil, fmt.Errorf("写入 manifest.json 失败: %w", err)
	}
	_ = CleanOldBackups(destinationRoot, machine, retention)

	report("备份完成", 100)
	return backupDir, manifest, nil
}

// CleanOldBackups 按机器前缀保留最新 retention 份备份，自动清理更旧副本。
func CleanOldBackups(destinationRoot, machineName string, retention int) error {
	if retention <= 0 {
		return nil
	}
	base := filepath.Join(destinationRoot, BackupFolderName)
	entries, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	prefix := sanitizeFileName(machineName) + "_"
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i] > dirs[j] })
	for i := retention; i < len(dirs); i++ {
		_ = os.RemoveAll(filepath.Join(base, dirs[i]))
	}
	return nil
}

// ListExistingBackups 列出目标盘 PCManager_Backup 下所有有效备份（按时间倒序）。
func ListExistingBackups(destinationRoot string) []ExistingBackup {
	base := filepath.Join(destinationRoot, BackupFolderName)
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var out []ExistingBackup
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		full := filepath.Join(base, e.Name())
		m, err := ReadBackupManifest(full)
		if err != nil {
			continue
		}
		out = append(out, ExistingBackup{
			Name:     e.Name(),
			FullPath: full,
			Manifest: *m,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// ReadBackupManifest 读取指定备份目录的 manifest.json。
func ReadBackupManifest(backupDir string) (*BackupManifest, error) {
	raw, err := os.ReadFile(filepath.Join(backupDir, ManifestFileName))
	if err != nil {
		return nil, err
	}
	var m BackupManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// RestoreBackup 将备份目录还原至目标位置；默认 overwrite=false 执行非破坏还原（跳过已存在文件）。
func RestoreBackup(
	ctx context.Context,
	backupDir string,
	selectedKeys map[string]bool,
	targetOverride map[string]string,
	overwrite bool,
	progress func(BackupProgress),
) error {
	manifest, err := ReadBackupManifest(backupDir)
	if err != nil {
		return fmt.Errorf("读取备份清单失败: %w", err)
	}
	currentMap := make(map[string]string)
	for _, t := range ResolveBackupTargets() {
		currentMap[t.Key] = t.SourcePath
	}
	for k, v := range targetOverride {
		currentMap[k] = v
	}

	var items []BackupManifestItem
	for _, it := range manifest.Items {
		if len(selectedKeys) == 0 || selectedKeys[it.Key] {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		return errors.New("未选择可还原的项目")
	}

	report := func(msg string, pct int) {
		if progress != nil {
			progress(BackupProgress{Message: msg, Percent: pct})
		}
	}

	var totalFiles uint64
	for _, it := range items {
		totalFiles += countDirFiles(filepath.Join(backupDir, it.Key))
	}
	if totalFiles == 0 {
		totalFiles = 1
	}
	var processed uint64
	for _, it := range items {
		src := filepath.Join(backupDir, it.Key)
		if info, err := os.Stat(src); err != nil || !info.IsDir() {
			continue
		}
		dst := currentMap[it.Key]
		if dst == "" {
			dst = it.SourcePath
		}
		if _, _, err := copyTree(ctx, src, dst, overwrite, it.DisplayName, totalFiles, &processed, report); err != nil {
			return err
		}
	}
	report("还原完成", 100)
	return nil
}

func copyTree(
	ctx context.Context,
	srcRoot, dstRoot string,
	overwrite bool,
	label string,
	totalFiles uint64,
	processed *uint64,
	report func(string, int),
) (fileCount uint64, totalBytes uint64, err error) {
	if err := os.MkdirAll(dstRoot, 0o755); err != nil {
		return 0, 0, err
	}
	err = filepath.WalkDir(srcRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			return nil
		}
		rel, rErr := filepath.Rel(srcRoot, path)
		if rErr != nil || rel == "." {
			return nil
		}
		dst := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if !overwrite {
			if _, stErr := os.Stat(dst); stErr == nil {
				fileCount++
				*processed++
				return nil
			}
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil
		}
		n, copyErr := copySingleFile(path, dst)
		if copyErr == nil {
			fileCount++
			totalBytes += n
		}
		*processed++
		if report != nil && (*processed%25 == 0 || *processed == totalFiles) {
			pct := int(*processed * 99 / totalFiles)
			if pct > 99 {
				pct = 99
			}
			report(fmt.Sprintf("%s：已处理 %d / %d 个文件", label, *processed, totalFiles), pct)
		}
		return nil
	})
	return fileCount, totalBytes, err
}

func copySingleFile(src, dst string) (uint64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(dst)
		return 0, err
	}
	return uint64(n), nil
}

func countDirFiles(root string) uint64 {
	var n uint64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func sanitizeFileName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "PC"
	}
	return b.String()
}

func systemDriveLetter() byte {
	d := strings.TrimSpace(os.Getenv("SystemDrive"))
	if len(d) > 0 {
		c := d[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		return c
	}
	return 'C'
}

// FormatBytes 格式化字节数为人类可读文本（零 Emoji）。
func FormatBytes(bytes uint64) string {
	const unit = 1024.0
	units := []string{"B", "KB", "MB", "GB", "TB"}
	val := float64(bytes)
	idx := 0
	for val >= unit && idx < len(units)-1 {
		val /= unit
		idx++
	}
	if idx == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.2f %s", val, units[idx])
}
