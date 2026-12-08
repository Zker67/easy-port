//go:build !windows

package secret

// Protect 在非 Windows 系统上不可用。
func Protect(string) (string, error) { return "", ErrUnsupported }

// Unprotect 在非 Windows 系统上不可用。
func Unprotect(string) (string, error) { return "", ErrUnsupported }
