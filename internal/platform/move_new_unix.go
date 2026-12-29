//go:build !windows

package platform

import (
	"errors"
	"os"
)

// MoveNewFile claims a new directory entry before dropping the old one.
func MoveNewFile(source, dest string) error {
	if err := os.Link(source, dest); err != nil {
		return err
	}
	if err := os.Remove(source); err != nil {
		return errors.Join(err, os.Remove(dest))
	}
	return nil
}
