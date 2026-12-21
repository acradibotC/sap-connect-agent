//go:build !windows

package wincred

const supported = false

// Read returns the user and password saved under target.
func Read(string) (string, string, error) { return "", "", ErrUnsupported }

// Write saves user and password under target, replacing what was there.
func Write(string, string, string) error { return ErrUnsupported }

// Delete removes target; a missing one is not an error.
func Delete(string) error { return ErrUnsupported }

// Exists reports whether target is saved.
func Exists(string) bool { return false }
