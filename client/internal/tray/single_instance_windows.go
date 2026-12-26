//go:build windows

package tray

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	singleInstanceRetryInterval = 150 * time.Millisecond
	asfwAny                     = uintptr(0xFFFFFFFF)
)

var (
	modUser32                    = windows.NewLazySystemDLL("user32.dll")
	procAllowSetForegroundWindow = modUser32.NewProc("AllowSetForegroundWindow")
)

// SingleInstanceGuard 持有跨权限 Win32 命名互斥量与唤醒事件，保障当前桌面会话仅运行单个托盘实例。
type SingleInstanceGuard struct {
	mu          sync.Mutex
	closed      bool
	mutexHandle windows.Handle
	wakeupEvent windows.Handle
	stopEvent   windows.Handle
	doneCh      chan struct{}
}

func sanitizeObjectName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		trimmed = "PCManagerAgent"
	}
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "PCManagerAgent"
	}
	return out
}

func singleInstanceObjectNames(name string) (mutexName, wakeupName string) {
	base := sanitizeObjectName(name)
	return `Local\` + base + `_Mutex_v1`, `Local\` + base + `_Wakeup_v1`
}

func currentUserSIDString() string {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return ""
	}
	return tu.User.Sid.String()
}

func buildSessionSecurityCandidates() []*windows.SecurityAttributes {
	var sddls []string
	if sid := currentUserSIDString(); sid != "" {
		sddls = append(sddls,
			fmt.Sprintf("D:(A;;GA;;;%s)(A;;GA;;;BA)(A;;GA;;;SY)S:(ML;;NW;;;LW)", sid),
			fmt.Sprintf("D:(A;;GA;;;%s)(A;;GA;;;AU)", sid),
		)
	}
	sddls = append(sddls,
		"D:(A;;GA;;;AU)S:(ML;;NW;;;LW)",
		"D:(A;;GA;;;AU)",
	)
	out := make([]*windows.SecurityAttributes, 0, len(sddls)+1)
	for _, sddl := range sddls {
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err != nil || sd == nil {
			continue
		}
		out = append(out, &windows.SecurityAttributes{
			Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
			SecurityDescriptor: sd,
		})
	}
	out = append(out, nil)
	return out
}

func createMutexWithCandidates(namePtr *uint16, candidates []*windows.SecurityAttributes) (windows.Handle, bool, error) {
	var lastErr error
	var sawDenied bool
	for _, sa := range candidates {
		h, err := windows.CreateMutex(sa, true, namePtr)
		if err == nil && h != 0 {
			return h, false, nil
		}
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
			return 0, true, nil
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			sawDenied = true
		}
		lastErr = err
	}
	if sawDenied {
		return 0, true, nil
	}
	if lastErr == nil {
		lastErr = errors.New("CreateMutex failed")
	}
	return 0, false, lastErr
}

func createWakeupEventWithCandidates(namePtr *uint16, candidates []*windows.SecurityAttributes) (windows.Handle, error) {
	var lastErr error
	for _, sa := range candidates {
		h, err := windows.CreateEvent(sa, 0, 0, namePtr)
		if h != 0 && (err == nil || errors.Is(err, windows.ERROR_ALREADY_EXISTS)) {
			return h, nil
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("CreateEvent failed")
	}
	return 0, lastErr
}

func signalWakeupEvent(wakeupNamePtr *uint16) error {
	if procAllowSetForegroundWindow.Find() == nil {
		_, _, _ = procAllowSetForegroundWindow.Call(asfwAny)
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, wakeupNamePtr)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h)
}

// AcquireSingleInstance 获取当前用户会话下的单实例保护锁；若已有实例运行则唤醒之并返回 (nil, false, err)。
func AcquireSingleInstance(name string, waitTimeout time.Duration, onWakeup func()) (*SingleInstanceGuard, bool, error) {
	mutexName, wakeupName := singleInstanceObjectNames(name)
	mutexPtr, err := windows.UTF16PtrFromString(mutexName)
	if err != nil {
		return nil, false, err
	}
	wakeupPtr, err := windows.UTF16PtrFromString(wakeupName)
	if err != nil {
		return nil, false, err
	}

	candidates := buildSessionSecurityCandidates()
	deadline := time.Now().Add(waitTimeout)
	var mutexHandle windows.Handle
	for {
		h, exists, createErr := createMutexWithCandidates(mutexPtr, candidates)
		if createErr == nil && !exists && h != 0 {
			mutexHandle = h
			break
		}
		if !exists && createErr != nil {
			return nil, false, createErr
		}
		if waitTimeout <= 0 || !time.Now().Before(deadline) {
			return nil, false, signalWakeupEvent(wakeupPtr)
		}
		time.Sleep(singleInstanceRetryInterval)
	}

	wakeupHandle, err := createWakeupEventWithCandidates(wakeupPtr, candidates)
	if err != nil {
		_ = windows.ReleaseMutex(mutexHandle)
		_ = windows.CloseHandle(mutexHandle)
		return nil, false, err
	}
	stopHandle, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(wakeupHandle)
		_ = windows.ReleaseMutex(mutexHandle)
		_ = windows.CloseHandle(mutexHandle)
		return nil, false, err
	}

	g := &SingleInstanceGuard{
		mutexHandle: mutexHandle,
		wakeupEvent: wakeupHandle,
		stopEvent:   stopHandle,
		doneCh:      make(chan struct{}),
	}
	go g.listenWakeups(onWakeup)
	return g, true, nil
}

func (g *SingleInstanceGuard) listenWakeups(onWakeup func()) {
	defer close(g.doneCh)
	handles := []windows.Handle{g.wakeupEvent, g.stopEvent}
	for {
		ev, err := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		if err != nil {
			return
		}
		switch ev {
		case windows.WAIT_OBJECT_0:
			if onWakeup != nil {
				go func() {
					defer func() { _ = recover() }()
					onWakeup()
				}()
			}
		default:
			return
		}
	}
}

// Close 停止唤醒监听并释放 Win32 同步内核对象。
func (g *SingleInstanceGuard) Close() error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil
	}
	g.closed = true
	stopEv, wakeEv, mutH, done := g.stopEvent, g.wakeupEvent, g.mutexHandle, g.doneCh
	g.stopEvent, g.wakeupEvent, g.mutexHandle = 0, 0, 0
	g.mu.Unlock()

	if stopEv != 0 {
		_ = windows.SetEvent(stopEv)
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
	}
	if mutH != 0 {
		_ = windows.ReleaseMutex(mutH)
		_ = windows.CloseHandle(mutH)
	}
	if wakeEv != 0 {
		_ = windows.CloseHandle(wakeEv)
	}
	if stopEv != 0 {
		_ = windows.CloseHandle(stopEv)
	}
	return nil
}
