package wechat

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Install 描述本机检测到的微信/企业微信数据目录。
type Install struct {
	Key         string `json:"key"`         // WeChat3 | WeChat4 | WXWork
	DisplayName string `json:"displayName"` // 微信 3.x | 微信 4.x | 企业微信
	Version     int    `json:"version"`     // 3 | 4 | 0
	DataPath    string `json:"dataPath"`
}

// AccountDatabase 描述单个微信 4.x 账号子目录与关键只读库路径。
type AccountDatabase struct {
	AccountDir string
	RootDir    string
	DBStorage  string
	ContactDB  string
}

// DirSizeResult 表示异步目录体积统计结果。
type DirSizeResult struct {
	Path      string `json:"path"`
	Bytes     uint64 `json:"bytes"`
	FileCount uint64 `json:"fileCount"`
	Err       error  `json:"-"`
}

// DetectInstalls 统一探测本机微信 3.x 与 4.x 数据根目录（只读查询，不计算大目录体积）。
func DetectInstalls() []Install {
	var out []Install
	if p := DetectV3(); p != "" {
		out = append(out, Install{
			Key:         "WeChat3",
			DisplayName: "微信 3.x",
			Version:     3,
			DataPath:    p,
		})
	}
	if p := DetectV4(); p != "" {
		out = append(out, Install{
			Key:         "WeChat4",
			DisplayName: "微信 4.x",
			Version:     4,
			DataPath:    p,
		})
	}
	return out
}

// DetectV3 定位微信 3.x 数据目录（注册表 FileSavePath -> %APPDATA%\Tencent\WeChat\All Users\config\*.ini -> 我的文档\WeChat Files）。
func DetectV3() string {
	if val := queryHKCUString(`Software\Tencent\WeChat`, "FileSavePath"); val != "" {
		if p := resolveBaseDir(val, "WeChat Files"); p != "" {
			return p
		}
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		if p := resolveFromINIs(filepath.Join(appData, `Tencent\WeChat\All Users\config`), "WeChat Files"); p != "" {
			return p
		}
	}
	if docs := UserDocumentsDir(); docs != "" {
		if p := existingDir(filepath.Join(docs, "WeChat Files")); p != "" {
			return p
		}
	}
	return ""
}

// DetectV4 定位微信 4.x 数据目录（%APPDATA%\Tencent\xwechat\config\*.ini -> 注册表 -> %USERPROFILE%\xwechat_files -> 我的文档\xwechat_files）。
func DetectV4() string {
	if appData := os.Getenv("APPDATA"); appData != "" {
		if p := resolveFromINIs(filepath.Join(appData, `Tencent\xwechat\config`), "xwechat_files"); p != "" {
			return p
		}
	}
	regCandidates := [][2]string{
		{`Software\Tencent\xwechat`, "FileSavePath"},
		{`Software\Tencent\xwechat`, "SavePath"},
		{`Software\Tencent\Weixin`, "FileSavePath"},
	}
	for _, rc := range regCandidates {
		if val := queryHKCUString(rc[0], rc[1]); val != "" {
			if p := resolveBaseDir(val, "xwechat_files"); p != "" {
				return p
			}
		}
	}
	if prof := os.Getenv("USERPROFILE"); prof != "" {
		if p := existingDir(filepath.Join(prof, "xwechat_files")); p != "" {
			return p
		}
	}
	if docs := UserDocumentsDir(); docs != "" {
		if p := existingDir(filepath.Join(docs, "xwechat_files")); p != "" {
			return p
		}
	}
	return ""
}

// DetectWXWork 定位企业微信本地数据目录。
func DetectWXWork() string {
	for _, name := range []string{"FileSavePath", "SavePath"} {
		if val := queryHKCUString(`Software\Tencent\WXWork`, name); val != "" {
			base := strings.TrimSpace(val)
			if p := existingDir(filepath.Join(base, "WXWork")); p != "" {
				return p
			}
			if p := existingDir(base); p != "" {
				return p
			}
		}
	}
	if docs := UserDocumentsDir(); docs != "" {
		if p := existingDir(filepath.Join(docs, "WXWork")); p != "" {
			return p
		}
	}
	return ""
}

// FindV4AccountDatabases 枚举微信 4.x 数据根目录下包含 db_storage\contact\contact.db 的账号目录。
func FindV4AccountDatabases(rootDir string) []AccountDatabase {
	if rootDir == "" {
		rootDir = DetectV4()
	}
	if rootDir == "" {
		return nil
	}
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return nil
	}
	var out []AccountDatabase
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		accountRoot := filepath.Join(rootDir, entry.Name())
		dbStorage := filepath.Join(accountRoot, "db_storage")
		contactDB := filepath.Join(dbStorage, "contact", "contact.db")
		if info, err := os.Stat(contactDB); err == nil && !info.IsDir() {
			out = append(out, AccountDatabase{
				AccountDir: entry.Name(),
				RootDir:    accountRoot,
				DBStorage:  dbStorage,
				ContactDB:  contactDB,
			})
		}
	}
	return out
}

// CalculateDirSizeAsync 异步按需统计大目录占用字节数与文件数，支持通过 ctx 随时中止避免阻塞主线程。
func CalculateDirSizeAsync(ctx context.Context, path string) <-chan DirSizeResult {
	ch := make(chan DirSizeResult, 1)
	go func() {
		defer close(ch)
		var totalBytes, fileCount uint64
		err := filepath.WalkDir(path, func(_ string, d fs.DirEntry, walkErr error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if walkErr != nil {
				return nil // 忽略单个受权限保护目录，继续统计其余文件
			}
			if d.IsDir() {
				return nil
			}
			fileCount++
			if info, err := d.Info(); err == nil {
				totalBytes += uint64(info.Size())
			}
			return nil
		})
		ch <- DirSizeResult{
			Path:      path,
			Bytes:     totalBytes,
			FileCount: fileCount,
			Err:       err,
		}
	}()
	return ch
}

func resolveFromINIs(dir, dataFolder string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".ini") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			val := strings.TrimSpace(line)
			if val == "" {
				continue
			}
			if p := resolveBaseDir(val, dataFolder); p != "" {
				return p
			}
			break
		}
	}
	return ""
}

func resolveBaseDir(value, dataFolder string) string {
	val := strings.TrimSpace(value)
	if val == "" || strings.EqualFold(val, "MyDocument:") {
		return ""
	}
	if p := existingDir(filepath.Join(val, dataFolder)); p != "" {
		return p
	}
	if strings.EqualFold(filepath.Base(val), dataFolder) {
		return existingDir(val)
	}
	return ""
}

func existingDir(path string) string {
	if path == "" {
		return ""
	}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return path
	}
	return ""
}
