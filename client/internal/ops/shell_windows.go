//go:build windows

package ops

import (
	"context"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"

	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
)

const createNoWindow = 0x08000000

func hiddenCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return cmd
}

func runPowerShellUTF8(ctx context.Context, script string) ([]byte, error) {
	wrapped := "$OutputEncoding=[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); " + script
	cmd := hiddenCommand(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", wrapped)
	return cmd.Output()
}

// RunShellCommand 执行远程或本地运维命令（PowerShell/CMD），并按系统 ANSI/GBK 代码页解码输出。
func RunShellCommand(ctx context.Context, shellKind, command string) (stdout string, stderr string, exitCode int, err error) {
	var cmd *exec.Cmd
	if shellKind == "cmd" {
		cmd = hiddenCommand(ctx, "cmd.exe", "/C", command)
	} else {
		wrapped := "$OutputEncoding=[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); " + command
		cmd = hiddenCommand(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", wrapped)
	}
	var outBuf, errBuf safeBuffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if shellKind == "cmd" {
		stdout = sysinfo.DecodeConsoleOutput(outBuf.Bytes())
		stderr = sysinfo.DecodeConsoleOutput(errBuf.Bytes())
	} else {
		stdout = string(outBuf.Bytes())
		stderr = string(errBuf.Bytes())
	}
	if runErr != nil {
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
		return stdout, stderr, exitCode, runErr
	}
	return stdout, stderr, 0, nil
}

// IsAdministrator 判断当前进程是否具备 Windows 管理员权限。
func IsAdministrator() bool {
	var sid *windows.SID
	err := windows.AllocateAndInitializeSid(
		&windows.SECURITY_NT_AUTHORITY,
		2,
		windows.SECURITY_BUILTIN_DOMAIN_RID,
		windows.DOMAIN_ALIAS_RID_ADMINS,
		0, 0, 0, 0, 0, 0,
		&sid,
	)
	if err != nil {
		return false
	}
	defer windows.FreeSid(sid)
	token := windows.Token(0)
	member, err := token.IsMember(sid)
	return err == nil && member
}

type safeBuffer struct {
	data []byte
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	const limit = 2 * 1024 * 1024
	if len(b.data) >= limit {
		return len(p), nil
	}
	remain := limit - len(b.data)
	if len(p) > remain {
		b.data = append(b.data, p[:remain]...)
	} else {
		b.data = append(b.data, p...)
	}
	return len(p), nil
}

func (b *safeBuffer) Bytes() []byte { return b.data }
