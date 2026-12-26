//go:build darwin || linux

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

func CopyFilesToClipboard(paths []string) error {
	return mygo.Clipboard.WriteFiles(paths...)
}

func runCUPSPrint(imagePath, printerName string, wait bool) error {
	if strings.TrimSpace(imagePath) == "" {
		return fmt.Errorf("empty image path")
	}
	abs, err := filepath.Abs(imagePath)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("print target is a directory")
	}
	printer, err := validatePrinterName(printerName)
	if err != nil {
		return err
	}
	lpPath, err := exec.LookPath("lp")
	if err != nil {
		return fmt.Errorf("CUPS print command (lp) is not installed")
	}
	var args []string
	if printer != "" {
		args = append(args, "-d", printer)
	}
	args = append(args, "--", abs)

	cmd := exec.Command(lpPath, args...)
	if wait {
		if out, err := cmd.CombinedOutput(); err != nil {
			msg := strings.TrimSpace(string(out))
			if msg != "" {
				return fmt.Errorf("lp failed: %w (%s)", err, msg)
			}
			return fmt.Errorf("lp failed: %w", err)
		}
		return nil
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("lp start failed: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// PrintImageFile submits imagePath to the default CUPS printer asynchronously via `lp`.
func PrintImageFile(imagePath string) error {
	return runCUPSPrint(imagePath, "", false)
}

// PrintImageFileWait submits imagePath to the default CUPS printer synchronously via `lp`.
func PrintImageFileWait(imagePath string) error {
	return runCUPSPrint(imagePath, "", true)
}

// PrintImageFileToPrinterWait submits imagePath to printerName via `lp -d` synchronously.
func PrintImageFileToPrinterWait(imagePath, printerName string) error {
	return runCUPSPrint(imagePath, printerName, true)
}

// OpenExternalURL opens a verified https:// URL in the user's default web browser.
func OpenExternalURL(rawURL string) error {
	clean, err := validateExternalHTTPSURL(rawURL)
	if err != nil {
		return err
	}
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	cmd := exec.Command(bin, clean)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// AllowForegroundRelaunch is a Windows-specific foreground permission hint (no-op on macOS/Linux).
func AllowForegroundRelaunch() {}

// OpenLocalFile opens an existing local file (e.g. a downloaded DMG, AppImage, or release archive)
// using the OS default handler. On Linux, downloaded .AppImage files are marked executable and launched directly.
func OpenLocalFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("empty file path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("path is a directory")
	}
	if runtime.GOOS == "linux" && strings.HasSuffix(strings.ToLower(abs), ".appimage") {
		if err := os.Chmod(abs, 0o755); err != nil {
			return fmt.Errorf("chmod AppImage: %w", err)
		}
		cmd := exec.Command(abs)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("launch AppImage: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
	bin := "xdg-open"
	if runtime.GOOS == "darwin" {
		bin = "open"
	}
	cmd := exec.Command(bin, abs)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
