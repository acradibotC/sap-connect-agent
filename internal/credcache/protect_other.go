//go:build !windows

package credcache

const supported = false

func protect([]byte) ([]byte, error)   { return nil, ErrUnsupported }
func unprotect([]byte) ([]byte, error) { return nil, ErrUnsupported }
