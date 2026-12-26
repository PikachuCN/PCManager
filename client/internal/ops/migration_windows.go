//go:build windows

package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modShell32              = windows.NewLazySystemDLL("shell32.dll")
	modOle32                = windows.NewLazySystemDLL("ole32.dll")
	procSHSetKnownFolder    = modShell32.NewProc("SHSetKnownFolderPath")
	procSHChangeNotify      = modShell32.NewProc("SHChangeNotify")
	procCoInitializeEx      = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize      = modOle32.NewProc("CoUninitialize")
	folderIDDesktop         = windows.GUID{Data1: 0xB4BFCC3A, Data2: 0xDB2C, Data3: 0x424C, Data4: [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
	folderIDDocuments       = windows.GUID{Data1: 0xFDD39AD0, Data2: 0x238F, Data3: 0x46AF, Data4: [8]byte{0xAD, 0xB4, 0x6C, 0x85, 0x48, 0x03, 0x69, 0xC7}}
)

const (
	shcneUpdateDir    = 0x00001000
	shcneAssocChanged = 0x08000000
	shcnfPathW        = 0x0005
	shcnfIDList       = 0x0000
	coinitApartment   = 0x2
)

func applyMigrationConfig(target MigrationTarget, newBase, newPath string) error {
	switch target.Kind {
	case MigrateDesktop:
		return setKnownShellFolder(&folderIDDesktop, "Desktop", target.CurrentPath, newPath)
	case MigrateDocuments:
		return setKnownShellFolder(&folderIDDocuments, "Personal", target.CurrentPath, newPath)
	case MigrateWeChat3:
		if err := setHKCUString(`Software\Tencent\WeChat`, "FileSavePath", newBase, false); err != nil {
			return err
		}
		_ = rewriteWeChatSavePathINI(filepath.Join(os.Getenv("APPDATA"), `Tencent\WeChat\All Users\config`), newBase)
		return nil
	case MigrateWeChat4:
		return rewriteWeChatSavePathINI(filepath.Join(os.Getenv("APPDATA"), `Tencent\xwechat\config`), newBase)
	default:
		return nil
	}
}

func setKnownShellFolder(guid *windows.GUID, regName, oldPath, newPath string) error {
	pathPtr, err := windows.UTF16PtrFromString(newPath)
	if err != nil {
		return err
	}
	hrInit, _, _ := procCoInitializeEx.Call(0, coinitApartment)
	if hrInit == 0 || hrInit == 1 {
		defer procCoUninitialize.Call()
	}
	hr, _, _ := procSHSetKnownFolder.Call(
		uintptr(unsafe.Pointer(guid)),
		0,
		0,
		uintptr(unsafe.Pointer(pathPtr)),
	)
	if hr != 0 {
		// 同步更新 User Shell Folders 与 Shell Folders 两处注册表键防止桌面“位置不可用”
		if err := setHKCUString(`Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, regName, newPath, true); err != nil {
			return err
		}
		if err := setHKCUString(`Software\Microsoft\Windows\CurrentVersion\Explorer\Shell Folders`, regName, newPath, false); err != nil {
			return err
		}
	}
	notifyShellFolderChanged(oldPath, newPath)
	return nil
}

func notifyShellFolderChanged(oldPath, newPath string) {
	if oldPtr, err := windows.UTF16PtrFromString(oldPath); err == nil {
		_, _, _ = procSHChangeNotify.Call(shcneUpdateDir, shcnfPathW, uintptr(unsafe.Pointer(oldPtr)), 0)
	}
	if newPtr, err := windows.UTF16PtrFromString(newPath); err == nil {
		_, _, _ = procSHChangeNotify.Call(shcneUpdateDir, shcnfPathW, uintptr(unsafe.Pointer(newPtr)), 0)
	}
	_, _, _ = procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}

func setHKCUString(subKey, name, value string, expand bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, subKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开注册表键 HKCU\\%s 失败: %w", subKey, err)
	}
	defer k.Close()
	if expand {
		return k.SetExpandStringValue(name, value)
	}
	return k.SetStringValue(name, value)
}

func rewriteWeChatSavePathINI(configDir, newBase string) error {
	entries, err := os.ReadDir(configDir)
	if err != nil {
		return fmt.Errorf("读取微信配置目录失败: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".ini") {
			continue
		}
		p := filepath.Join(configDir, e.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var lines []string
		for _, ln := range strings.Split(string(raw), "\n") {
			t := strings.TrimSpace(ln)
			if t != "" {
				lines = append(lines, t)
			}
		}
		if len(lines) != 1 {
			continue
		}
		line := lines[0]
		if strings.EqualFold(line, "MyDocument:") || (len(line) >= 2 && line[1] == ':') {
			return os.WriteFile(p, []byte(newBase), 0o644)
		}
	}
	return fmt.Errorf("未找到可安全改写的单行微信路径配置 ini")
}
