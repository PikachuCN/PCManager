//go:build windows

package tray

import (
	"sync"

	"golang.org/x/sys/windows"
)

const win11BackdropMinBuild = 22621

var windowsSupportsSystemBackdrop = sync.OnceValue(func() bool {
	major, _, build := windows.RtlGetNtVersionNumbers()
	return major > 10 || (major == 10 && build >= win11BackdropMinBuild)
})

func platformSupportsSystemBackdrop() bool {
	return windowsSupportsSystemBackdrop()
}
