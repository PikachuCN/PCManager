//go:build !windows

package wechat

import (
	"os"
	"path/filepath"
)

func queryHKCUString(string, string) string { return "" }

func UserDocumentsDir() string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, "Documents")
}

func UserDesktopDir() string {
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, "Desktop")
}
