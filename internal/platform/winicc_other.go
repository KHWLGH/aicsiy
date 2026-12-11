//go:build !windows

package platform

func MonitorDeviceName(_ uintptr) string { return "" }

func MonitorDisplayColorInfo(_ uintptr) ([]byte, float32, string) { return nil, 203.0, "" }
