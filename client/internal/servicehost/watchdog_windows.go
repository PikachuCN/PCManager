//go:build windows

package servicehost

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/pcmanager/pcmanager-agent/internal/ipc"
	"github.com/pcmanager/pcmanager-agent/internal/logger"
)

const (
	noActiveConsoleSession = 0xFFFFFFFF
	tokenAllAccess         = windows.STANDARD_RIGHTS_REQUIRED | 0xFFFF
	securityImpersonation  = 2
	tokenPrimary           = 1
	createUnicodeEnv       = 0x00000400
	detachedProcess        = 0x00000008
)

var (
	modKernel32WT                  = windows.NewLazySystemDLL("kernel32.dll")
	modAdvapi32WT                  = windows.NewLazySystemDLL("advapi32.dll")
	modWtsapi32                    = windows.NewLazySystemDLL("wtsapi32.dll")
	modUserenv                     = windows.NewLazySystemDLL("userenv.dll")
	procWTSGetActiveConsoleSession = modKernel32WT.NewProc("WTSGetActiveConsoleSessionId")
	procCreateProcessAsUserW       = modAdvapi32WT.NewProc("CreateProcessAsUserW")
	procWTSQueryUserToken          = modWtsapi32.NewProc("WTSQueryUserToken")
	procCreateEnvironmentBlock     = modUserenv.NewProc("CreateEnvironmentBlock")
	procDestroyEnvironmentBlock    = modUserenv.NewProc("DestroyEnvironmentBlock")
)

// WatchDesktopTray 在 Session 0 系统服务内每 3 秒巡检活跃交互用户会话，
// 一旦发现桌面托盘未连接命名管道，即通过 WTSQueryUserToken + CreateProcessAsUser 自动拉起 `--tray --autostart`。
func WatchDesktopTray(ctx context.Context, ipcServer *ipc.Server, exePath string) {
	if exePath == "" {
		exePath, _ = os.Executable()
	}
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	var lastLaunch time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if ipcServer != nil && ipcServer.HasActiveTray() {
				continue
			}
			// 避免刚拉起尚未连上管道期间重复触发
			if time.Since(lastLaunch) < 3*time.Second {
				continue
			}
			sid := activeConsoleSessionID()
			if sid == noActiveConsoleSession || sid == 0 {
				continue
			}
			if err := launchTrayInSession(sid, exePath); err != nil {
				logger.Warn("watchdog", "在用户桌面会话 %d 拉起托盘失败: %v", sid, err)
			} else {
				lastLaunch = time.Now()
				logger.Info("watchdog", "检测到托盘离线，已在用户会话 %d 重新拉起桌面托盘", sid)
			}
		}
	}
}

func activeConsoleSessionID() uint32 {
	if procWTSGetActiveConsoleSession.Find() != nil {
		return noActiveConsoleSession
	}
	r, _, _ := procWTSGetActiveConsoleSession.Call()
	return uint32(r)
}

func launchTrayInSession(sessionID uint32, exePath string) error {
	if procWTSQueryUserToken.Find() != nil {
		return fmt.Errorf("wtsapi32.WTSQueryUserToken 不可用")
	}
	var userToken windows.Token
	r, _, callErr := procWTSQueryUserToken.Call(uintptr(sessionID), uintptr(unsafe.Pointer(&userToken)))
	if r == 0 || userToken == 0 {
		return fmt.Errorf("WTSQueryUserToken(session=%d) 失败: %v", sessionID, callErr)
	}
	defer userToken.Close()

	var primaryToken windows.Token
	if err := windows.DuplicateTokenEx(
		userToken,
		tokenAllAccess,
		nil,
		securityImpersonation,
		tokenPrimary,
		&primaryToken,
	); err != nil {
		return fmt.Errorf("DuplicateTokenEx 失败: %w", err)
	}
	defer primaryToken.Close()

	var envBlock uintptr
	if procCreateEnvironmentBlock.Find() == nil {
		rEnv, _, _ := procCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&envBlock)), uintptr(primaryToken), 0)
		if rEnv != 0 && envBlock != 0 {
			defer procDestroyEnvironmentBlock.Call(envBlock)
		}
	}

	cmdLine, err := windows.UTF16PtrFromString(fmt.Sprintf(`"%s" --tray --autostart`, exePath))
	if err != nil {
		return err
	}
	workDir, _ := windows.UTF16PtrFromString(filepath.Dir(exePath))
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)

	si := windows.StartupInfo{
		Cb:      uint32(unsafe.Sizeof(windows.StartupInfo{})),
		Desktop: desktop,
	}
	var pi windows.ProcessInformation

	flags := uint32(detachedProcess)
	if envBlock != 0 {
		flags |= createUnicodeEnv
	}
	rProc, _, procErr := procCreateProcessAsUserW.Call(
		uintptr(primaryToken),
		0,
		uintptr(unsafe.Pointer(cmdLine)),
		0,
		0,
		0,
		uintptr(flags),
		envBlock,
		uintptr(unsafe.Pointer(workDir)),
		uintptr(unsafe.Pointer(&si)),
		uintptr(unsafe.Pointer(&pi)),
	)
	if rProc == 0 {
		return fmt.Errorf("CreateProcessAsUserW 失败: %v", procErr)
	}
	_ = windows.CloseHandle(pi.Thread)
	_ = windows.CloseHandle(pi.Process)
	return nil
}
