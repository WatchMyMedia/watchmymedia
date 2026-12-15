//go:build !linux

package playback

// cgroupCPUQuota is 0 where there are no cgroups.
func cgroupCPUQuota() int { return 0 }
