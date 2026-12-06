//go:build !windows

package platform

func MonitorUsesSystemColorManagement(_ uintptr) bool { return false }

func MonitorICCProfile(_ uintptr) []byte { return nil }
