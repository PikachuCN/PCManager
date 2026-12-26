//go:build windows

package servicehost

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/pcmanager/pcmanager-agent/internal/config"
	"github.com/pcmanager/pcmanager-agent/internal/ops"
)

const (
	seeMaskNoCloseProcess = 0x00000040
	swHideWindow          = 0
)

var (
	modShell32Install    = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW  = modShell32Install.NewProc("ShellExecuteExW")
)

type shellExecuteInfoW struct {
	CbSize       uint32
	FMask        uint32
	Hwnd         uintptr
	LpVerb       *uint16
	LpFile       *uint16
	LpParameters *uint16
	LpDirectory  *uint16
	NShow        int32
	HInstApp     uintptr
	LpIDList     uintptr
	LpClass      *uint16
	HkeyClass    uintptr
	DwHotKey     uint32
	HIconOrMon   uintptr
	HProcess     windows.Handle
}

// InstallServiceElevated 提供界面「一键安装后台服务」能力：
// - 若当前已具备管理员权限，直接执行 Install 注册并启动 PCManagerService；
// - 若当前为普通用户权限，通过 Win32 ShellExecuteExW("runas") 提权执行 `--install`，
//   继承当前服务端地址与注册口令，并阻塞等待管理员安装进程完成。
func InstallServiceElevated(serverURL, token, brandName string, defaults config.BuildDefaults) error {
	if ops.IsAdministrator() {
		return Install(serverURL, token, brandName, defaults)
	}
	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取当前程序路径失败: %w", err)
	}

	var args []string
	args = append(args, "--install")
	if u := strings.TrimSpace(serverURL); u != "" {
		args = append(args, "--server-url", quoteWinArg(u))
	}
	if tok := strings.TrimSpace(token); tok != "" {
		args = append(args, "--token", quoteWinArg(tok))
	}
	if b := config.SanitizeBrandName(brandName); b != "" {
		args = append(args, "--brand-name", quoteWinArg(b))
	}
	paramStr := strings.Join(args, " ")

	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	filePtr, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	paramPtr, err := windows.UTF16PtrFromString(paramStr)
	if err != nil {
		return err
	}

	sei := shellExecuteInfoW{
		CbSize:       uint32(unsafe.Sizeof(shellExecuteInfoW{})),
		FMask:        seeMaskNoCloseProcess,
		LpVerb:       verbPtr,
		LpFile:       filePtr,
		LpParameters: paramPtr,
		NShow:        swHideWindow,
	}
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return errors.New("已取消管理员权限授权")
		}
		return fmt.Errorf("请求管理员权限安装服务失败: %v", callErr)
	}
	if sei.HProcess == 0 || sei.HProcess == windows.InvalidHandle {
		return errors.New("未能跟踪提权安装进程状态")
	}
	defer windows.CloseHandle(sei.HProcess)

	waitSt, err := windows.WaitForSingleObject(sei.HProcess, windows.INFINITE)
	if err != nil || waitSt != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("等待服务安装完成失败: %v", err)
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(sei.HProcess, &exitCode); err != nil {
		return fmt.Errorf("读取安装进程退出码失败: %w", err)
	}
	if exitCode != 0 {
		return fmt.Errorf("后台服务安装进程返回异常退出码 %d", exitCode)
	}
	return nil
}

func quoteWinArg(s string) string {
	escaped := strings.ReplaceAll(s, `"`, `\"`)
	return `"` + escaped + `"`
}
