//go:build !windows && !darwin && !linux

package platform

func IsFileAssociated() bool                    { return false }
func RegisterFileAssociations() error           { return nil }
func UnregisterFileAssociations() error         { return nil }
func SupportedImageExtensionsWindows() []string { return nil }
