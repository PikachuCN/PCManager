package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pcmanager/pcmanager-agent/internal/config"
	"github.com/pcmanager/pcmanager-agent/internal/logger"
	"github.com/pcmanager/pcmanager-agent/internal/servicehost"
	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
	"github.com/pcmanager/pcmanager-agent/internal/updater"
)

// 编译期通过 -ldflags 注入的默认版本与引导参数：
// 升级空地址通用 OTA 包时，已安装机器的 %ProgramData%\PCManager\agent.json 配置始终优先并完整保留。
var (
	Version                = "1.0.0-dev"
	Commit                 = "none"
	BuildTime              = ""
	DefaultServerURL       = ""
	DefaultEnrollmentToken = ""
	DefaultBrandName       = ""
	OtaPublicKey           = ""
)

func buildDefaults() config.BuildDefaults {
	return config.BuildDefaults{
		Version:                Version,
		DefaultServerURL:       DefaultServerURL,
		DefaultEnrollmentToken: DefaultEnrollmentToken,
		DefaultBrandName:       DefaultBrandName,
		OtaPublicKey:           OtaPublicKey,
	}
}

func main() {
	var (
		flagService     bool
		flagTray        bool
		flagAutostart   bool
		flagPortable    bool
		flagInstall     bool
		flagUninstall   bool
		flagHealthcheck bool
		flagApplyUpdate string
		flagUpdateTgt   string
		flagServerURL   string
		flagToken       string
		flagBrandName   string
	)

	flag.BoolVar(&flagService, "service", false, "以 Windows SCM 系统服务模式运行 (PCManagerService)")
	flag.BoolVar(&flagTray, "tray", false, "以用户桌面托盘与按需原生 GPU 界面模式运行")
	flag.BoolVar(&flagAutostart, "autostart", false, "静默启动驻留托盘，不立即打开主窗口")
	flag.BoolVar(&flagPortable, "portable", false, "以独立单进程方式运行（不依赖系统服务，兼容旧参数）")
	flag.BoolVar(&flagInstall, "install", false, "安装并注册 PCManagerService 系统服务与托盘自启")
	flag.BoolVar(&flagUninstall, "uninstall", false, "卸载 PCManagerService 系统服务与托盘自启")
	flag.BoolVar(&flagHealthcheck, "healthcheck", false, "执行防失联 OTA 启动自检并输出 OK")
	flag.StringVar(&flagApplyUpdate, "apply-update", "", "原子替换指定新版本二进制并执行自检回滚")
	flag.StringVar(&flagUpdateTgt, "target", "", "配合 --apply-update 指定目标主程序路径")
	flag.StringVar(&flagServerURL, "server-url", "", "覆盖或初始化服务端地址")
	flag.StringVar(&flagToken, "token", "", "覆盖或初始化注册口令 EnrollmentToken")
	flag.StringVar(&flagBrandName, "brand-name", "", "覆盖或初始化企业定制客户端显示名称（最长 32 字符）")
	flag.Parse()

	if flagHealthcheck {
		runHealthcheck()
		return
	}

	if flagApplyUpdate != "" {
		target := strings.TrimSpace(flagUpdateTgt)
		if target == "" {
			target = servicehost.InstalledExePath()
		}
		if err := updater.ApplyAtomicUpdate(context.Background(), flagApplyUpdate, target, Version, 0, "", nil, nil); err != nil {
			fmt.Fprintf(os.Stderr, "OTA 原子更新失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("OTA 原子更新与自检成功")
		return
	}

	if flagInstall {
		if err := servicehost.Install(flagServerURL, flagToken, flagBrandName, buildDefaults()); err != nil {
			fmt.Fprintf(os.Stderr, "安装失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("PCManagerService 安装并启动成功")
		return
	}

	if flagUninstall {
		if err := servicehost.Uninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "卸载失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("PCManagerService 卸载完成")
		return
	}

	// 若被 Windows SCM 直接启动或显式传入 --service，则进入 Session 0 系统服务角色
	if flagService || servicehost.IsWindowsServiceSession() {
		configureLogFile(config.DefaultProgramDataPath())
		store, err := openStoreWithOverrides(config.DefaultProgramDataPath(), flagServerURL, flagToken, flagBrandName)
		if err != nil {
			logger.Error("main", "加载系统级配置失败: %v", err)
			os.Exit(1)
		}
		if err := runServiceRole(store); err != nil {
			logger.Error("service", "服务退出: %v", err)
			os.Exit(1)
		}
		return
	}

	// 显式 --tray 或位于已安装目录且系统服务已注册时，进入桌面托盘角色
	if flagTray || (!flagPortable && servicehost.IsRunningInstalled() && servicehost.IsServiceRegistered()) {
		configureLogFile(config.DefaultProgramDataPath())
		store, err := openStoreWithOverrides(config.DefaultProgramDataPath(), flagServerURL, flagToken, flagBrandName)
		if err != nil {
			logger.Error("tray", "加载配置失败: %v", err)
			os.Exit(1)
		}
		runTrayRole(store, flagAutostart)
		return
	}

	// 默认直接双击（未安装服务态）：单进程独立运行并可随时点击「一键安装后台服务」注册系统守护
	cfgPath := config.PortableConfigPath()
	configureLogFile(cfgPath)
	store, err := openStoreWithOverrides(cfgPath, flagServerURL, flagToken, flagBrandName)
	if err != nil {
		logger.Error("standalone", "加载本地运行配置失败: %v", err)
		os.Exit(1)
	}
	runStandaloneRole(store, flagAutostart)
}

func runHealthcheck() {
	prof := sysinfo.CollectProfile()
	if prof.HardwareUUID == "" {
		fmt.Fprintln(os.Stderr, "FAIL: HardwareUUID 为空")
		os.Exit(1)
	}
	fmt.Printf("OK %s (%s)\n", Version, prof.HardwareUUID)
}

func configureLogFile(cfgPath string) {
	logPath := filepath.Join(filepath.Dir(cfgPath), "logs", "agent.log")
	logger.Default().SetFilePath(logPath)
}

func openStoreWithOverrides(path, serverURL, token, brandName string) (*config.Store, error) {
	store, err := config.OpenStore(path, buildDefaults())
	if err != nil {
		return nil, err
	}
	cleanBrand := config.SanitizeBrandName(brandName)
	if strings.TrimSpace(serverURL) != "" || strings.TrimSpace(token) != "" || cleanBrand != "" {
		_, err = store.Update(func(c *config.AgentConfig) error {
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
		})
		if err != nil {
			return nil, err
		}
	}
	return store, nil
}

func signalContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sigCh:
			cancel()
		case <-ctx.Done():
		}
		signal.Stop(sigCh)
	}()
	return ctx, cancel
}

func nowTimestampStr() string {
	return time.Now().Format("15:04:05")
}
