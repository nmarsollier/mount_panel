//go:build !windows

package alpaca

import "golang.org/x/sys/unix"

// setReuseOptions applies the ASCOM Alpaca Discovery port-sharing socket options
// for Linux/macOS: SO_REUSEADDR and SO_REUSEPORT (ALP42).
func setReuseOptions(fd int) error {
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		return err
	}
	return unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
}
