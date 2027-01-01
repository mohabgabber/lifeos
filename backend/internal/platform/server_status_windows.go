package platform

import (
	"golang.org/x/sys/windows"
	"os"
)

func PlatformResources(out Fields) {
	var born, exit, kernel, user windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &born, &exit, &kernel, &user) == nil {
		ticks := func(v windows.Filetime) uint64 { return uint64(v.HighDateTime)<<32 | uint64(v.LowDateTime) }
		out["cpuMillis"] = (ticks(kernel) + ticks(user)) / 10000
	}
	p, err := windows.UTF16PtrFromString(os.TempDir())
	var available, total, free uint64
	if err == nil && windows.GetDiskFreeSpaceEx(p, &available, &total, &free) == nil && total > 0 && available <= total {
		out["diskAvailableBytes"] = available
		out["diskTotalBytes"] = total
	}
}
