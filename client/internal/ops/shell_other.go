//go:build !windows

package ops

import (
	"context"
	"errors"
	"os/exec"
)

func hiddenCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, name, args...)
}

func runPowerShellUTF8(context.Context, string) ([]byte, error) {
	return nil, errors.New("powershell only supported on windows")
}

func RunShellCommand(ctx context.Context, _, command string) (string, string, int, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), "", 1, err
	}
	return string(out), "", 0, nil
}

func IsAdministrator() bool { return false }
