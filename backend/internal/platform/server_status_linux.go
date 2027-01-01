package platform

import (
	"syscall"
)

func StageFreeBytes(dir string) (int64, bool) {
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) != nil || fs.Bsize <= 0 || fs.Bavail > fs.Blocks {
		return 0, false
	}
	n := int64(fs.Bavail) * int64(fs.Bsize)
	return n, n >= 0
}

// The production database and container root share the host volume.
// /tmp is a small, separate tmpfs and must never set the library allowance.
func PlatformResources(out Fields) {
	var cpu syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &cpu) == nil {
		out["cpuMillis"] = (cpu.Utime.Nano() + cpu.Stime.Nano()) / 1000000
	}
	var fs syscall.Statfs_t
	if syscall.Statfs("/", &fs) == nil && fs.Bsize > 0 && fs.Blocks > 0 && fs.Bavail <= fs.Blocks {
		out["diskAvailableBytes"] = fs.Bavail * uint64(fs.Bsize)
		out["diskTotalBytes"] = fs.Blocks * uint64(fs.Bsize)
	}
}
