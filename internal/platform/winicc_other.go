//go:build !windows

package platform

func MonitorUsesSystemColorManagement(_ uintptr) bool { return false }

func MonitorICCProfile(_ uintptr) []byte { return nil }

func MonitorSDRWhiteLevelNits(_ uintptr) float32 { return 203.0 }
