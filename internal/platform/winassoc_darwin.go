//go:build darwin

package platform

import (
	"fmt"
	"os"
	"os/exec"
)

const macOSLSRegisterPath = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"

// IsFileAssociated reports whether aicsiy is running from inside a macOS .app bundle
// (file type associations are declared via the bundle's Info.plist CFBundleDocumentTypes).
func IsFileAssociated() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	_, ok := findMacAppBundle(exe)
	return ok
}

// RegisterFileAssociations refreshes Launch Services for the enclosing .app bundle via lsregister.
// Bare CLI binaries outside a .app bundle cannot register macOS document associations directly.
func RegisterFileAssociations() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	bundle, ok := findMacAppBundle(exe)
	if !ok {
		return fmt.Errorf("macOS file associations require running inside aicsiy.app bundle")
	}
	if _, err := os.Stat(macOSLSRegisterPath); err != nil {
		return fmt.Errorf("Launch Services lsregister tool unavailable: %w", err)
	}
	return exec.Command(macOSLSRegisterPath, "-f", bundle).Run()
}

// UnregisterFileAssociations is a no-op on macOS (managed via Finder Get Info or removing the .app bundle).
func UnregisterFileAssociations() error {
	return nil
}

// SupportedImageExtensionsWindows returns nil on macOS.
func SupportedImageExtensionsWindows() []string { return nil }
