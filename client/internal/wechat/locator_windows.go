//go:build windows

package wechat

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func queryHKCUString(subKey, valueName string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, subKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(valueName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

// UserDocumentsDir 读取当前用户的「我的文档」实际路径（支持已迁移到 D:\Documents 的场景）。
func UserDocumentsDir() string {
	if raw := queryHKCUString(`Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, "Personal"); raw != "" {
		expanded := expandWinEnvVars(raw)
		if info, err := os.Stat(expanded); err == nil && info.IsDir() {
			return expanded
		}
	}
	if raw := queryHKCUString(`Software\Microsoft\Windows\CurrentVersion\Explorer\Shell Folders`, "Personal"); raw != "" {
		if info, err := os.Stat(raw); err == nil && info.IsDir() {
			return raw
		}
	}
	if prof := os.Getenv("USERPROFILE"); prof != "" {
		return filepath.Join(prof, "Documents")
	}
	return ""
}

// UserDesktopDir 读取当前用户的「桌面」实际路径。
func UserDesktopDir() string {
	if raw := queryHKCUString(`Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, "Desktop"); raw != "" {
		expanded := expandWinEnvVars(raw)
		if info, err := os.Stat(expanded); err == nil && info.IsDir() {
			return expanded
		}
	}
	if raw := queryHKCUString(`Software\Microsoft\Windows\CurrentVersion\Explorer\Shell Folders`, "Desktop"); raw != "" {
		if info, err := os.Stat(raw); err == nil && info.IsDir() {
			return raw
		}
	}
	if prof := os.Getenv("USERPROFILE"); prof != "" {
		return filepath.Join(prof, "Desktop")
	}
	return ""
}

func expandWinEnvVars(raw string) string {
	s := raw
	for _, key := range []string{"USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "SystemDrive"} {
		val := os.Getenv(key)
		if val != "" {
			s = replaceFold(s, "%"+key+"%", val)
		}
	}
	return s
}

func replaceFold(s, old, repl string) string {
	lo := strings.ToLower(s)
	lold := strings.ToLower(old)
	idx := strings.Index(lo, lold)
	if idx < 0 {
		return s
	}
	return s[:idx] + repl + replaceFold(s[idx+len(old):], old, repl)
}
