//go:build !linux && !darwin && !freebsd && !netbsd && !openbsd

package obsrun

func isatty(uintptr) bool { return false }
