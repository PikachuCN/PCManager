//go:build windows

package servicehost

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/pcmanager/pcmanager-agent/internal/config"
	"github.com/pcmanager/pcmanager-agent/internal/logger"
)

const (
	ServiceName        = "PCManagerService"
	ServiceDisplayName = "PCManager 企业电脑运维服务"
	ServiceDescription = "PCManager Session 0 常驻后台运维服务，提供安全隧道连接、桌面托盘守护与静默原子更新。"
	TrayRunValueName   = "PCManagerTray"
	runRegistryPath    = `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`
)

// InstallDir 返回系统级安装目录 %ProgramFiles%\PCManager。
func InstallDir() string {
	pf := strings.TrimSpace(os.Getenv("ProgramFiles"))
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, "PCManager")
}

// InstalledExePath 返回已安装客户端主程序绝对路径。
func InstalledExePath() string {
	return filepath.Join(InstallDir(), "pcmanager-agent.exe")
}

// IsRunningInstalled 判断当前进程是否位于标准安装目录。
func IsRunningInstalled() bool {
	cur, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(cur), filepath.Clean(InstalledExePath()))
}

// IsWindowsServiceSession 报告当前进程是否由 Windows SCM 作为系统服务拉起。
func IsWindowsServiceSession() bool {
	inService, err := svc.IsWindowsService()
	return err == nil && inService
}

// IsServiceRegistered 以只读权限查询 PCManagerService 是否已注册到 Windows SCM（普通标准用户亦可准确检测）。
func IsServiceRegistered() bool {
	hSCM, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false
	}
	defer windows.CloseServiceHandle(hSCM)

	namePtr, err := windows.UTF16PtrFromString(ServiceName)
	if err != nil {
		return false
	}
	hSvc, err := windows.OpenService(hSCM, namePtr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false
	}
	_ = windows.CloseServiceHandle(hSvc)
	return true
}

// Install 将当前客户端安装到 %ProgramFiles%\PCManager\pcmanager-agent.exe，
// 保留或初始化 %ProgramData%\PCManager\agent.json，注册自动恢复系统服务并写入 HKLM Run 托盘自启。
func Install(serverURL, token, brandName string, defaults config.BuildDefaults) error {
	srcExe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取当前程序路径失败: %w", err)
	}
	targetExe := InstalledExePath()
	if err := os.MkdirAll(InstallDir(), 0o755); err != nil {
		return fmt.Errorf("创建安装目录失败: %w", err)
	}

	// 初始化或保留本机配置（绝不因升级空地址通用包而丢失原服务器地址与定制品牌名）
	store, err := config.OpenStore(config.DefaultProgramDataPath(), defaults)
	if err != nil {
		return err
	}
	cleanBrand := config.SanitizeBrandName(brandName)
	if strings.TrimSpace(serverURL) != "" || strings.TrimSpace(token) != "" || cleanBrand != "" {
		if _, err := store.Update(func(c *config.AgentConfig) error {
			if strings.TrimSpace(serverURL) != "" {
				c.ServerURL = config.NormalizeServerURL(serverURL)
			}
			if strings.TrimSpace(token) != "" {
				c.EnrollmentToken = strings.TrimSpace(token)
			}
			if cleanBrand != "" {
				c.BrandName = cleanBrand
			}
			return nil
		}); err != nil {
			return err
		}
	} else {
		if err := store.Save(); err != nil {
			return err
		}
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接 Windows 服务管理器失败（请使用管理员权限执行 --install）: %w", err)
	}
	defer m.Disconnect()

	// 若服务已存在，先停止服务以便覆盖可执行文件
	if existing, openErr := m.OpenService(ServiceName); openErr == nil {
		_, _ = existing.Control(svc.Stop)
		waitServiceStopped(existing, 8*time.Second)
		_ = existing.Close()
	}

	if !strings.EqualFold(filepath.Clean(srcExe), filepath.Clean(targetExe)) {
		if err := copyBinary(srcExe, targetExe); err != nil {
			return fmt.Errorf("复制客户端到 %s 失败: %w", targetExe, err)
		}
	}

	s, err := m.OpenService(ServiceName)
	if err != nil {
		s, err = m.CreateService(ServiceName, targetExe, mgr.Config{
			DisplayName: ServiceDisplayName,
			Description: ServiceDescription,
			StartType:   mgr.StartAutomatic,
		}, "--service")
		if err != nil {
			return fmt.Errorf("注册系统服务失败: %w", err)
		}
	} else {
		cfg, _ := s.Config()
		cfg.BinaryPathName = fmt.Sprintf(`"%s" --service`, targetExe)
		cfg.DisplayName = ServiceDisplayName
		cfg.Description = ServiceDescription
		cfg.StartType = mgr.StartAutomatic
		_ = s.UpdateConfig(cfg)
	}
	defer s.Close()

	// 配置 SCM 异常崩溃自动重启恢复策略（5s / 10s / 30s）
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 86400)

	// 写入 HKLM Run 托盘自启（服务 watchdog 同时提供 3 秒保活兜底）
	if k, _, regErr := registry.CreateKey(registry.LOCAL_MACHINE, runRegistryPath, registry.SET_VALUE); regErr == nil {
		_ = k.SetStringValue(TrayRunValueName, fmt.Sprintf(`"%s" --tray --autostart`, targetExe))
		_ = k.Close()
	}

	if err := s.Start(); err != nil && !strings.Contains(strings.ToLower(err.Error()), "already running") {
		return fmt.Errorf("启动系统服务失败: %w", err)
	}
	logger.Info("install", "PCManagerService 已安装并启动: %s", targetExe)
	return nil
}

// Uninstall 停止并移除系统服务与开机托盘自启项。
func Uninstall() error {
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, runRegistryPath, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(TrayRunValueName)
		_ = k.Close()
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接 Windows 服务管理器失败（请以管理员权限执行 --uninstall）: %w", err)
	}
	defer m.Disconnect()

	if s, err := m.OpenService(ServiceName); err == nil {
		_, _ = s.Control(svc.Stop)
		waitServiceStopped(s, 8*time.Second)
		delErr := s.Delete()
		_ = s.Close()
		if delErr != nil {
			return fmt.Errorf("删除系统服务失败: %w", delErr)
		}
	}
	if !IsRunningInstalled() {
		_ = os.Remove(InstalledExePath())
		_ = os.Remove(InstallDir())
	}
	logger.Info("install", "PCManagerService 已卸载")
	return nil
}

func waitServiceStopped(s *mgr.Service, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		st, err := s.Query()
		if err != nil || st.State == svc.Stopped {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func copyBinary(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".installing"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(dst)
	return os.Rename(tmp, dst)
}

// ServiceRunner 定义系统服务主循环回调。
type ServiceRunner func(ctx context.Context) error

type scmHandler struct {
	run ServiceRunner
}

func (h *scmHandler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- h.run(ctx)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: accepted}

	for {
		select {
		case err := <-errCh:
			if err != nil && ctx.Err() == nil {
				logger.Error("service", "服务主循环异常退出: %v", err)
			}
			changes <- svc.Status{State: svc.StopPending}
			return false, 0
		case req := <-r:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case <-errCh:
				case <-time.After(5 * time.Second):
				}
				return false, 0
			}
		}
	}
}

// RunService 以 Windows SCM 标准服务方式运行（若在控制台调试执行 --service，则直接前台运行便于开发验证）。
func RunService(runner ServiceRunner) error {
	if IsWindowsServiceSession() {
		return svc.Run(ServiceName, &scmHandler{run: runner})
	}
	return runner(context.Background())
}
