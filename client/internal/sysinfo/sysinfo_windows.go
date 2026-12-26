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
	procGetTickCount64       = modKernel32.NewProc("GetTickCount64")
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

// Sampler 维护上次 CPU 采样计数，按需产出实时系统指标与全盘分区明细。
type Sampler struct {
	mu         sync.Mutex
	prevIdle   uint64
	prevKernel uint64
	prevUser   uint64
}

// NewSampler 创建实时指标采样器。
func NewSampler() *Sampler {
	s := &Sampler{}
	s.cpuPercent()
	return s
}

// Sample 采集一次 CPU/内存/全盘分区/运行时长/前台窗口指标。
func (s *Sampler) Sample() Metrics {
	cpu := s.cpuPercent()
	memPct, memUsed, memTotal := queryMemory()
	disks := EnumDiskVolumes()

	var diskPct, diskUsed, diskTotal, diskFree float64
	sysDrive := strings.ToUpper(strings.TrimSpace(os.Getenv("SystemDrive")))
	if sysDrive == "" {
		sysDrive = "C:"
	}
	if !strings.HasSuffix(sysDrive, `\`) {
		sysDrive += `\`
	}
	for _, d := range disks {
		if strings.EqualFold(d.Drive, sysDrive) {
			diskPct = d.UsedPercent
			diskUsed = d.UsedGB
			diskTotal = d.TotalGB
			diskFree = d.FreeGB
			break
		}
	}
	if diskTotal == 0 {
		diskPct, diskUsed, diskTotal, diskFree = queryDiskC()
	}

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
		Disks:             disks,
		UptimeSeconds:     QueryUptimeSeconds(),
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

// QueryUptimeSeconds 调用 kernel32!GetTickCount64 返回精确系统开机秒数。
func QueryUptimeSeconds() uint64 {
	if procGetTickCount64.Find() != nil {
		return 0
	}
	ms, _, _ := procGetTickCount64.Call()
	return uint64(ms) / 1000
}

// EnumDiskVolumes 枚举本机全部固定磁盘与可移动盘分区（C:/D:/E:...）及其卷标、文件系统与占用率。
func EnumDiskVolumes() []DiskVolume {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	const gb = 1024.0 * 1024.0 * 1024.0
	var out []DiskVolume
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		root := string([]byte{byte('A' + i), ':', '\\'})
		rootPtr, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		dtype := windows.GetDriveType(rootPtr)
		if dtype != windows.DRIVE_FIXED && dtype != windows.DRIVE_REMOVABLE {
			continue
		}
		var freeAvail, totalBytes, totalFree uint64
		if err := windows.GetDiskFreeSpaceEx(rootPtr, &freeAvail, &totalBytes, &totalFree); err != nil || totalBytes == 0 {
			continue
		}
		var volName [261]uint16
		var fsName [261]uint16
		_ = windows.GetVolumeInformation(rootPtr, &volName[0], uint32(len(volName)), nil, nil, nil, &fsName[0], uint32(len(fsName)))
		usedBytes := saturatingSub(totalBytes, freeAvail)
		out = append(out, DiskVolume{
			Drive:       root,
			Label:       strings.TrimSpace(windows.UTF16ToString(volName[:])),
			FileSystem:  strings.TrimSpace(windows.UTF16ToString(fsName[:])),
			TotalGB:     float64(totalBytes) / gb,
			FreeGB:      float64(freeAvail) / gb,
			UsedGB:      float64(usedBytes) / gb,
			UsedPercent: float64(usedBytes) / float64(totalBytes) * 100.0,
			IsRemovable: dtype == windows.DRIVE_REMOVABLE,
		})
	}
	return out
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

// queryGPUModels 遍历 Windows 显示适配器注册表类获取独显与核显型号（纯只读注册表，零 WMI 进程开销）。
func queryGPUModels() []string {
	const displayClassBase = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	var realGPUs []string
	var fallbackGPUs []string
	seen := make(map[string]struct{})

	for i := 0; i < 16; i++ {
		sub := fmt.Sprintf(`%s\%04d`, displayClassBase, i)
		desc := strings.TrimSpace(readRegistryString(registry.LOCAL_MACHINE, sub, "DriverDesc"))
		if desc == "" {
			continue
		}
		key := strings.ToLower(desc)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if strings.Contains(key, "microsoft basic display") ||
			strings.Contains(key, "remote display") ||
			strings.Contains(key, "iddcx") ||
			strings.Contains(key, "virtual display") {
			fallbackGPUs = append(fallbackGPUs, desc)
			continue
		}
		realGPUs = append(realGPUs, desc)
	}
	if len(realGPUs) > 0 {
		return realGPUs
	}
	return fallbackGPUs
}

// CollectProfile 采集本机稳定硬件画像与维修级基础配置信息（纯 Go Win32 + 注册表）。
func CollectProfile() HardwareProfile {
	hostname, _ := os.Hostname()
	username := os.Getenv("USERNAME")
	osVer := readOSVersion()
	cpuModel := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
	cpuIdent := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "Identifier")
	machineGUID := readRegistryString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, "MachineGuid")

	manufacturer := cleanVendorText(readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemManufacturer"))
	productModel := cleanVendorText(readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemProductName"))
	boardVendor := cleanVendorText(readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "BaseBoardManufacturer"))
	boardProduct := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "BaseBoardProduct")
	biosVer := strings.TrimSpace(readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "BIOSVersion"))
	sysVolSerial := querySystemVolumeSerial()

	// 保持 HardwareUUID 输入与既有基线 100% 稳定一致
	smbios := machineGUID
	if smbios == "" {
		rawMfr := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemManufacturer")
		rawProd := readRegistryString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemProductName")
		smbios = rawMfr + ":" + rawProd
	}
	hwid := ComputeHardwareUUID(smbios, boardProduct, cpuIdent+"|"+cpuModel, sysVolSerial)

	_, _, totalMemGB := queryMemory()
	_, _, diskTotalGB, diskFreeGB := queryDiskC()
	localIP, mac, ifaceName := DetectPrimaryNetworkWithName()
	gpus := queryGPUModels()

	sn := cleanVendorText(boardProduct)
	if sn == "" {
		sn = sysVolSerial
	}

	return HardwareProfile{
		HardwareUUID:   hwid,
		Hostname:       hostname,
		Username:       username,
		OSVersion:      osVer,
		Arch:           runtime.GOARCH,
		Manufacturer:   manufacturer,
		ProductModel:   productModel,
		BoardVendor:    boardVendor,
		BoardModel:     cleanVendorText(boardProduct),
		BIOSVersion:    biosVer,
		CPUModel:       strings.TrimSpace(cpuModel),
		CPUCores:       runtime.NumCPU(),
		LogicalCPUs:    runtime.NumCPU(),
		GPUModels:      gpus,
		TotalMemoryMB:  uint64(totalMemGB * 1024),
		DiskTotalGB:    diskTotalGB,
		DiskFreeGB:     diskFreeGB,
		NetworkAdapter: ifaceName,
		LocalIP:        localIP,
		MACAddress:     mac,
		SerialNumber:   strings.TrimSpace(sn),
		SMBIOSUUID:     strings.TrimSpace(machineGUID),
		BoardSerial:    strings.TrimSpace(boardProduct),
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

// DecodeConsoleOutput 使用 Windows 当前系统 ANSI/GBK 代码页将命令行子进程输出精准解码为 UTF-8。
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
