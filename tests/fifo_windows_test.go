//go:build windows

package tests

// makeFIFO is unsupported on Windows (no named pipes via Mkfifo).
func makeFIFO(string) bool { return false }
