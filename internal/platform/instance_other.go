//go:build !windows

package platform

func TryForwardToExistingInstance(_ []string, _ string) bool { return false }

func StartInstanceListener(_ func(paths []string, action string)) func() { return func() {} }

func MarkInstanceActive() {}
