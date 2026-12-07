//go:build !windows

package tests

import "syscall"

// makeFIFO creates a named pipe at path (Unix only; syscall.Mkfifo does
// not exist on Windows, so this must live behind a build tag rather than
// a runtime GOOS check).
func makeFIFO(path string) bool {
	return syscall.Mkfifo(path, 0o600) == nil
}
