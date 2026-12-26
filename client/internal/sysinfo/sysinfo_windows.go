//go:build windows

package sysinfo

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	modKernel32              = windows.NewLazySystemDLL("kernel32.dll")
	modUser32                = windows.NewLazySystemDLL("user32.dll")
	procGetSystemTimes       = modKernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = modKernel32.NewProc("GlobalMemoryStatusEx")
	procGetVolumeInformation = modKernel32.NewProc("GetVolumeInformationW")
	procGetACP               = modKernel32.NewProc("GetACP")
	procMultiByteToWideChar  = modKernel32.NewProc("MultiByteToWideChar")
	procGetForegroundWindow  = modUser32.NewProc("GetForegroundWindow")
	procGetWindowTextW       = modUser32.NewProc("GetWindowTextW")
	procGetWindowThreadPID   = modUser32.NewProc("GetWindowThreadProcessId")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

// Sampler 维护上次 CPU 采样计数，按需产出实时系统指标。
type Sampler struct {
	mu         sync.Mutex
	prevIdle   uint64
	prevKernel uint64
	prevUser   uint64
}

// NewSampler 创建实时指标采样器。
func NewSampler() *Sampler {
	s := &Sampler{}
	// 预热首次基线
	s.cpuPercent()
	return s
}

// Sample 采集一次 CPU/内存/C盘/前台窗口指标。
func (s *Sampler) Sample() Metrics {
	cpu := s.cpuPercent()
	memPct, memUsed, memTotal := queryMemory()
	diskPct, diskUsed, diskTotal, diskFree := queryDiskC()
	localIP, _ := DetectPrimaryNetwork()
	fgTitle, fgProc := QueryForegroundWindow()
	return Metrics{
		CPUPercent:        cpu,
		MemoryPercent:     memPct,
		MemoryUsedGB:      memUsed,
		MemoryTotalGB:     memTotal,
		DiskCPercent:      diskPct,
		DiskCUsedGB:       diskUsed,
		DiskCTotalGB:      diskTotal,
		DiskCFreeGB:       diskFree,
		LocalIP:           localIP,
		ForegroundWindow:  fgTitle,
		ForegroundProcess: fgProc,
	}
}

func (s *Sampler) cpuPercent() float64 {
	var idle, kernel, user windows.Filetime
	r, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if r == 0 {
		return 0
	}
	idleU := filetimeToUint64(idle)
	kernelU := filetimeToUint64(kernel)
	userU := filetimeToUint64(user)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prevKernel == 0 && s.prevUser == 0 {
		s.prevIdle = idleU
		s.prevKernel = kernelU
		s.prevUser = userU
		return 0
	}
	idleDelta := saturatingSub(idleU, s.prevIdle)
	totalDelta := saturatingSub(kernelU, s.prevKernel) + saturatingSub(userU, s.prevUser)
	s.prevIdle = idleU
	s.prevKernel = kernelU
	s.prevUser = userU
	if totalDelta == 0 {
		return 0
	}
	busy := saturatingSub(totalDelta, idleDelta)
	pct := float64(busy) / float64(totalDelta) * 100.0
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func filetimeToUint64(ft windows.Filetime) uint64 {
	return (uint64(ft.HighDateTime) << 32) | uint64(ft.LowDateTime)
}

func saturatingSub(a, b uint64) uint64 {
	if a <= b {
		return 0
	}
	return a - b
}

func queryMemory() (percent, usedGB, totalGB float64) {
	ms := memoryStatusEx{Length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r == 0 || ms.TotalPhys == 0 {
		return 0, 0, 0
	}
	const gb = 1024.0 * 1024.0 * 1024.0
	totalGB = float64(ms.TotalPhys) / gb
	usedBytes := saturatingSub(ms.TotalPhys, ms.AvailPhys)
	usedGB = float64(usedBytes) / gb
	percent = float64(ms.MemoryLoad)
	return percent, usedGB, totalGB
}

func queryDiskC() (percent, usedGB, totalGB, freeGB float64) {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	if !strings.HasSuffix(drive, `\`) {
		drive += `\`
	}
	p, err := windows.UTF16PtrFromString(drive)
	if err != nil {
		return 0, 0, 0, 0
	}
	var freeAvail, totalBytes, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &freeAvail, &totalBytes, &totalFree); err != nil || totalBytes == 0 {
		return 0, 0, 0, 0
	}
	const gb = 1024.0 * 1024.0 * 1024.0
	totalGB = float64(totalBytes) / gb
	freeGB = float64(freeAvail) / gb
	usedBytes := saturatingSub(totalBytes, freeAvail)
	usedGB = float64(usedBytes) / gb
	percent = float64(usedBytes) / float64(totalBytes) * 100.0
	return percent, usedGB, totalGB, freeGB
}

// CollectProfile 采集本机稳定硬件画像与唯一 HardwareUUID（纯 Go Win32 + 注册表，无外部依赖）。
func CollectProfile() HardwareProfile {
	hostname, _ := os.Hostname()
	username := os.Getenv("USERNAME")
	osVer := readOSVersion()
	cpuModel := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
	cpuIdent := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "Identifier")
	machineGUID := readRegistryString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, "MachineGuid")
	boardSerial := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "BaseBoardProduct")
	biosSerial := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemProductName")
	sysManufacturer := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemManufacturer")
	sysVolSerial := querySystemVolumeSerial()

	// 组合 SMBIOS/Cryptography 与硬件序列，确保在同一台 Windows 物理/虚拟机上高度稳定
	smbios := machineGUID
	if smbios == "" {
		smbios = sysManufacturer + ":" + biosSerial
	}
	hwid := ComputeHardwareUUID(smbios, boardSerial, cpuIdent+"|"+cpuModel, sysVolSerial)

	_, _, totalMemGB := queryMemory()
	_, _, diskTotalGB, diskFreeGB := queryDiskC()
	localIP, mac := DetectPrimaryNetwork()

	sn := boardSerial
	if sn == "" {
		sn = sysVolSerial
	}

	return HardwareProfile{
		HardwareUUID:  hwid,
		Hostname:      hostname,
		Username:      username,
		OSVersion:     osVer,
		Arch:          runtime.GOARCH,
		CPUModel:      strings.TrimSpace(cpuModel),
		CPUCores:      runtime.NumCPU(),
		TotalMemoryMB: uint64(totalMemGB * 1024),
		DiskTotalGB:   diskTotalGB,
		DiskFreeGB:    diskFreeGB,
		LocalIP:       localIP,
		MACAddress:    mac,
		SerialNumber:  strings.TrimSpace(sn),
		SMBIOSUUID:    strings.TrimSpace(machineGUID),
		BoardSerial:   strings.TrimSpace(boardSerial),
	}
}

func readOSVersion() string {
	product := readRegistryString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "ProductName")
	display := readRegistryString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "DisplayVersion")
	build := readRegistryString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "CurrentBuildNumber")
	maj, min, ntBuild := windows.RtlGetNtVersionNumbers()
	if ntBuild >= 22000 && strings.Contains(product, "Windows 10") {
		product = strings.Replace(product, "Windows 10", "Windows 11", 1)
	}
	if product == "" {
		return fmt.Sprintf("Windows %d.%d (Build %d)", maj, min, ntBuild)
	}
	if display != "" && build != "" {
		return fmt.Sprintf("%s %s (Build %s)", product, display, build)
	}
	if build != "" {
		return fmt.Sprintf("%s (Build %s)", product, build)
	}
	return product
}

func readRegistryString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(val)
}

func querySystemVolumeSerial() string {
	drive := os.Getenv("SystemDrive")
	if drive == "" {
		drive = "C:"
	}
	if !strings.HasSuffix(drive, `\`) {
		drive += `\`
	}
	p, err := windows.UTF16PtrFromString(drive)
	if err != nil {
		return ""
	}
	var serial uint32
	r, _, _ := procGetVolumeInformation.Call(
		uintptr(unsafe.Pointer(p)),
		0, 0,
		uintptr(unsafe.Pointer(&serial)),
		0, 0, 0, 0,
	)
	if r == 0 || serial == 0 {
		return ""
	}
	return fmt.Sprintf("%08X", serial)
}

// QueryForegroundWindow 被动读取当前前台窗口标题与所属进程名（纯只读 Win32 API）。
func QueryForegroundWindow() (title, procName string) {
	if procGetForegroundWindow.Find() != nil {
		return "", ""
	}
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "", ""
	}
	var buf [512]uint16
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n > 0 {
		title = strings.TrimSpace(windows.UTF16ToString(buf[:n]))
	}
	var pid uint32
	_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid > 0 {
		procName = queryProcessBaseName(pid)
	}
	return title, procName
}

func queryProcessBaseName(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var buf [windows.MAX_PATH]uint16
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil || size == 0 {
		return ""
	}
	full := windows.UTF16ToString(buf[:size])
	idx := strings.LastIndexAny(full, `\/`)
	if idx >= 0 && idx+1 < len(full) {
		return full[idx+1:]
	}
	return full
}

// DecodeConsoleOutput 使用 Windows 当前系统 ANSI/GBK 代码页将命令行子进程输出精准解码为 UTF-8，
// 防止 slmgr.vbs / cscript / cmd 等中文输出乱码。
func DecodeConsoleOutput(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	acp, _, _ := procGetACP.Call()
	if acp == 0 {
		acp = 65001
	}
	need, _, _ := procMultiByteToWideChar.Call(
		acp,
		0,
		uintptr(unsafe.Pointer(&raw[0])),
		uintptr(len(raw)),
		0,
		0,
	)
	if need == 0 {
		return string(raw)
	}
	wide := make([]uint16, need)
	written, _, _ := procMultiByteToWideChar.Call(
		acp,
		0,
		uintptr(unsafe.Pointer(&raw[0])),
		uintptr(len(raw)),
		uintptr(unsafe.Pointer(&wide[0])),
		need,
	)
	if written == 0 {
		return string(raw)
	}
	return windows.UTF16ToString(wide[:written])
}
