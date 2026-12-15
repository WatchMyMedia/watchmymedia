package playback

import "os"

// cgroupCPUQuota is the CPU limit of the server's cgroups (cgroupQuota).
func cgroupCPUQuota() int {
	self, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0
	}
	return cgroupQuota(string(self), os.ReadFile)
}
