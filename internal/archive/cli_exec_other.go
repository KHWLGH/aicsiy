//go:build !windows

package archive

import "os/exec"

func configureCommand(_ *exec.Cmd) {}

func query7ZipRegistryDirs() []string { return nil }
