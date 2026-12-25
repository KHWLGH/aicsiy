//go:build !windows && !darwin && !linux

package platform

func MonitorDeviceName(_ uintptr) string { return "" }

func MonitorDisplayColorInfo(_ uintptr) ([]byte, float32, string) { return nil, 203.0, "" }

func WatchDisplayChanges(_ func()) func() { return func() {} }
