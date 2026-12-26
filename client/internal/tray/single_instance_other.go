//go:build !windows

package tray

import "time"

type SingleInstanceGuard struct{}

func AcquireSingleInstance(string, time.Duration, func()) (*SingleInstanceGuard, bool, error) {
	return &SingleInstanceGuard{}, true, nil
}

func (*SingleInstanceGuard) Close() error { return nil }
