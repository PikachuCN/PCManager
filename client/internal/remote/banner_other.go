//go:build !windows

package remote

type Win32ControlBanner struct{}

func DefaultBanner() *Win32ControlBanner { return &Win32ControlBanner{} }
func (*Win32ControlBanner) SetVisible(bool) {}
