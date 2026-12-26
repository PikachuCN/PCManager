package liteui

import (
	"context"
	"fmt"
	"strings"

	"github.com/pcmanager/pcmanager-agent/internal/ops"
	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
	"github.com/pcmanager/pcmanager-agent/internal/wechat"
)

// NavSection 表示宽屏双栏界面左侧导航栏的各个功能分区。
type NavSection string

const (
	NavHome       NavSection = "home"
	NavBackup     NavSection = "backup"
	NavMigration  NavSection = "migration"
	NavActivation NavSection = "activation"
	NavNetDiag    NavSection = "netdiag"
	NavServer     NavSection = "server"
)

// IsToolNav 判断当前导航分区是否属于需要口令保护（服务守护态下）的 IT 运维工具。
func IsToolNav(nav NavSection) bool {
	return nav != NavHome
}

// NetDiagTab 表示「网络诊断」工作台内的三个子视图。
type NetDiagTab string

const (
	NetTabLinkCheck NetDiagTab = "linkcheck"
	NetTabPing      NetDiagTab = "ping"
	NetTabSpeedTest NetDiagTab = "speedtest"
)

// ToastTone 表示内联提示条语义级别。
type ToastTone string

const (
	ToastInfo    ToastTone = "info"
	ToastSuccess ToastTone = "success"
	ToastWarning ToastTone = "warning"
	ToastError   ToastTone = "error"
)

// StatusSnapshot 聚合宽屏双栏主看板与 IT 运维工具所需的实时状态、硬件配置单与磁盘分区快照。
type StatusSnapshot struct {
	BrandName        string                  `json:"brandName,omitempty"`
	ServiceInstalled bool                    `json:"serviceInstalled"`
	ServiceRunning   bool                    `json:"serviceRunning"`
	Online           bool                    `json:"online"`
	Connecting       bool                    `json:"connecting"`
	Hostname         string                  `json:"hostname"`
	HardwareUUID     string                  `json:"hardwareUuid"`
	DeviceID         string                  `json:"deviceId"`
	MCMSAssetCode    string                  `json:"mcmsAssetCode"`
	GroupName        string                  `json:"groupName"`
	ServerURL        string                  `json:"serverUrl"`
	EnrollmentToken  string                  `json:"enrollmentToken"`
	RTTMs            int64                   `json:"rttMs"`
	PublicIP         string                  `json:"publicIp"`
	Version          string                  `json:"version"`
	LastError        string                  `json:"lastError"`
	DefaultPassword  bool                    `json:"defaultPassword"`
	KMSServer        string                  `json:"kmsServer"`
	BackupDest       string                  `json:"backupDest"`
	MigrationDest    string                  `json:"migrationDest"`
	Profile          sysinfo.HardwareProfile `json:"profile"`
	Metrics          sysinfo.Metrics         `json:"metrics"`
	WeChat           wechat.ArchiveSummary   `json:"wechat"`
}

// Backend 将原生 mygo/ui 视图与系统服务 IPC / 独立桌面运行时完全解耦，便于无头单测与零循环依赖。
type Backend interface {
	GetStatus() StatusSnapshot
	GetTheme() string
	SetTheme(theme string) error
	SyncNow(ctx context.Context) (string, error)
	CheckUpdate(ctx context.Context) (string, error)
	CopyDiagnosticSummary() error
	InstallBackgroundService(ctx context.Context) error
	MinimizeToTray()

	// 本地 IT 运维口令鉴权（服务守护态启用；未安装服务态直接可用）
	VerifyAdminPassword(password string) bool
	ChangeAdminPassword(oldPassword, newPassword string) error

	// 1. 备份与还原
	ListBackupTargets() []ops.BackupTarget
	ScanDrives() []ops.DriveCandidate
	AnalyzeBackupTargets(ctx context.Context, targets []ops.BackupTarget) ops.AnalysisResult
	RunBackup(ctx context.Context, targets []ops.BackupTarget, destRoot string) (string, error)
	ListExistingBackups(destRoot string) []ops.ExistingBackup
	RunRestore(ctx context.Context, backupDir string, overwrite bool) error

	// 2. 目录迁移
	ListMigrationTargets() []ops.MigrationTarget
	RunMigration(ctx context.Context, target ops.MigrationTarget, newBase string, deleteSource bool) (string, error)

	// 3. 系统激活
	QueryActivationStatus(ctx context.Context) (*ops.ActivationStatus, error)
	RunKMSActivation(ctx context.Context, kmsServer string) (string, error)

	// 4. 网络诊断（拓扑/四层全链路体检/DNS缓存刷新/TCP端口探测/ICMP Ping/双模流式网速测试）
	GetNetworkTopology() ops.NetworkTopology
	RunFullLinkCheck(ctx context.Context) ops.LinkCheckResult
	FlushDNSCache() error
	ProbeTCPPort(ctx context.Context, target string) ops.TCPProbeResult
	PingHostOnce(host string) (rttMs float64, resolvedIP string, err error)
	RunSpeedTest(ctx context.Context, mode string, onProgress func(ops.SpeedProgress)) ops.SpeedTestResult

	// 5. 服务器配置与环形日志
	SaveServerConfig(serverURL, token string) error
	TestServerConnectivity(ctx context.Context, serverURL string) (int64, error)
	RecentLogs(limit int) []string
}

// FormatPercent 格式化百分比显示。
func FormatPercent(v float64) string {
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return fmt.Sprintf("%.0f%%", v)
}

// FormatGB 格式化 GB 数值。
func FormatGB(v float64) string {
	if v <= 0 {
		return "--"
	}
	return fmt.Sprintf("%.1f GB", v)
}

// EffectiveBrandName 规范化界面展示的企业定制客户端名称（空值回退 "PCManager"）。
func EffectiveBrandName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "PCManager"
	}
	return s
}

// NormalizeTheme 规范化主题名称为 dark 或 light。
func NormalizeTheme(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "light") {
		return "light"
	}
	return "dark"
}
