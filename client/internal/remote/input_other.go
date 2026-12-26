//go:build !windows

package remote

import "errors"

type LocalInputInjector struct{}

func (LocalInputInjector) InjectInput(InputEvent, ScreenRegion) error {
	return errors.New("SendInput only supported on Windows")
}
