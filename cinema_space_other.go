//go:build !linux

package main

// Only Linux hosts mount the dedicated Transmission staging filesystem.
func stageFreeBytes(string) (int64, bool) { return 0, false }
