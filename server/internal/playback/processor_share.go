package playback

import (
	"path"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// processorShare is how much processor the server and its ffmpeg have:
// the processors the system lets it use (runtime.NumCPU, which follows a
// container's --cpuset-cpus on Linux) and, on Linux, the share its cgroups
// allow (a container's --cpus or a service's CPUQuota), in thousandths of
// a processor, 0 when nothing limits it. A kept detection names both
// (capsKey), so the processor's speed is measured again on a machine that
// has changed.
func processorShare() (cpus, quota int) {
	return runtime.NumCPU(), cgroupCPUQuota()
}

// cgroupQuota is the smallest CPU limit on the way from each cgroup that
// self (the text of /proc/self/cgroup) names up to its hierarchy's root, in
// thousandths of a processor, 0 when there is none. A container usually
// sees its own cgroup at the root of /sys/fs/cgroup while /proc/self/cgroup
// names it from the host's, so the walk to the root finds it either way.
// read is os.ReadFile, and a file it can't read is no limit.
func cgroupQuota(self string, read func(string) ([]byte, error)) int {
	least := 0
	take := func(millis int) {
		if millis > 0 && (least == 0 || millis < least) {
			least = millis
		}
	}
	walk := func(root, from string, limit func(dir string) int) {
		for dir := path.Clean("/" + from); ; dir = path.Dir(dir) {
			take(limit(path.Join(root, dir)))
			if dir == "/" {
				return
			}
		}
	}
	for line := range strings.SplitSeq(self, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		switch {
		case parts[0] == "0" && parts[1] == "":
			// cgroup v2: cpu.max is "max 100000" or "150000 100000".
			walk("/sys/fs/cgroup", parts[2], func(dir string) int {
				b, err := read(path.Join(dir, "cpu.max"))
				if err != nil {
					return 0
				}
				quota, period, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
				return millicores(quota, period)
			})
		case slices.Contains(strings.Split(parts[1], ","), "cpu"):
			// cgroup v1: a quota of -1 is none.
			for _, root := range []string{"/sys/fs/cgroup/cpu", "/sys/fs/cgroup/cpu,cpuacct"} {
				walk(root, parts[2], func(dir string) int {
					quota, err := read(path.Join(dir, "cpu.cfs_quota_us"))
					if err != nil {
						return 0
					}
					period, err := read(path.Join(dir, "cpu.cfs_period_us"))
					if err != nil {
						return 0
					}
					return millicores(strings.TrimSpace(string(quota)), strings.TrimSpace(string(period)))
				})
			}
		}
	}
	return least
}

// millicores is quota microseconds of processor time each period
// microseconds, in thousandths of a processor; 0 for none or nonsense.
func millicores(quota, period string) int {
	q, err := strconv.ParseInt(quota, 10, 64)
	if err != nil || q <= 0 {
		return 0
	}
	p, err := strconv.ParseInt(period, 10, 64)
	if err != nil || p <= 0 {
		return 0
	}
	return int(max(1, q*1000/p))
}
