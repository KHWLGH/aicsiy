//go:build !windows

package platform

func BeginInstanceBootstrap(_ bool, _ []string, _ string) (bool, func()) { return false, func() {} }

func StartInstanceListener(_ func(paths []string, action string)) func() { return func() {} }

func MarkInstanceActive() {}
