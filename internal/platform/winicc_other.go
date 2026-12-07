//go:build !windows

package platform

func MonitorUsesSystemColorManagement(_ uintptr) bool { return false }

func MonitorICCProfile(_ uintptr) []byte { return nil }

func MonitorSDRWhiteLevelNits(_ uintptr) float32 { return 203.0 }

func MonitorDeviceName(_ uintptr) string { return "" }

func MonitorDisplayColorInfo(_ uintptr) ([]byte, float32, string) { return nil, 203.0, "" }
