//go:build !windows

package sysinfo

import "errors"

func WriteClipboardText(string) error {
	return errors.New("clipboard only supported on Windows")
}
