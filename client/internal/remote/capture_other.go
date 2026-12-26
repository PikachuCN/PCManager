//go:build !windows

package remote

import "errors"

func VirtualScreenRegion() ScreenRegion { return ScreenRegion{} }
func EnumMonitors() []MonitorInfo       { return nil }

type LocalCapturer struct{}

func (LocalCapturer) CaptureMonitorJPEG(int, int, int) (*CaptureResult, error) {
	return nil, errors.New("GDI capture only supported on Windows")
}

func CaptureSnapshot(int, int) (*CaptureResult, error) {
	return nil, errors.New("GDI capture only supported on Windows")
}
