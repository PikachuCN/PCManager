//go:build !windows

package servicehost

import (
	"context"
	"errors"

	"github.com/pcmanager/pcmanager-agent/internal/config"
	"github.com/pcmanager/pcmanager-agent/internal/ipc"
)

const ServiceName = "PCManagerService"

type ServiceRunner func(ctx context.Context) error

func InstallDir() string                       { return "" }
func InstalledExePath() string                 { return "" }
func IsRunningInstalled() bool                 { return false }
func IsWindowsServiceSession() bool            { return false }
func IsServiceRegistered() bool                { return false }
func Install(string, string, string, config.BuildDefaults) error { return errors.New("windows only") }
func InstallServiceElevated(string, string, string, config.BuildDefaults) error {
	return errors.New("windows only")
}
func Uninstall() error                         { return errors.New("windows only") }
func RunService(runner ServiceRunner) error    { return runner(context.Background()) }
func WatchDesktopTray(ctx context.Context, _ *ipc.Server, _ string) { <-ctx.Done() }
