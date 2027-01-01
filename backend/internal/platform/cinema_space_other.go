//go:build !linux

package platform

// Only Linux hosts mount the dedicated Transmission staging filesystem.
func StageFreeBytes(string) (int64, bool) { return 0, false }
