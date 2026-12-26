//go:build !windows

package tray

func platformSupportsSystemBackdrop() bool { return false }
