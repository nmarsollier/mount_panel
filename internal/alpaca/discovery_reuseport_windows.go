//go:build windows

package alpaca

import "syscall"

// setReuseOptions applies the ASCOM Alpaca Discovery port-sharing socket option
// for Windows: SO_REUSEADDR (ALP42).
func setReuseOptions(fd int) error {
	return syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
}
