package monitoring

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/shirou/gopsutil/v4/disk"
)

// disk.Partitions re-parses the mount table on every call: measured 92 us on a
// 33-mount host where the two statfs calls that follow cost 1.5 us together. So
// the table, not the statfs, is what to cache. The cache is keyed on the
// identity of /proc/mounts and /proc/self/mountinfo: when either changes, the
// next report re-reads.
var (
	// diskPartitionsFn is a seam; tests replace it to count reads.
	diskPartitionsFn = disk.Partitions
	// diskUsageFn is a seam; the 200-mount scale test counts the statfs calls.
	diskUsageFn = disk.Usage
	// mountTableStampFn is a seam returning a cheap identity for the mount table.
	mountTableStampFn = func() string {
		var b strings.Builder
		for _, path := range []string{"/proc/mounts", "/proc/self/mountinfo"} {
			info, err := os.Stat(path)
			if err != nil {
				// Unknown identity: never serve a cached table.
				return ""
			}
			fmt.Fprintf(&b, "%s:%d:%d;", path, info.ModTime().UnixNano(), info.Size())
		}
		return b.String()
	}
	diskPartitionCache struct {
		sync.Mutex
		entries map[bool]diskPartitionCacheEntry
	}
)

type diskPartitionCacheEntry struct {
	stamp string
	parts []disk.PartitionStat
}

func cachedPartitions(all bool) ([]disk.PartitionStat, error) {
	stamp := mountTableStampFn()
	if stamp == "" {
		return diskPartitionsFn(all)
	}
	diskPartitionCache.Lock()
	entry, ok := diskPartitionCache.entries[all]
	diskPartitionCache.Unlock()
	if ok && entry.stamp == stamp {
		return entry.parts, nil
	}
	parts, err := diskPartitionsFn(all)
	if err != nil {
		return nil, err
	}
	diskPartitionCache.Lock()
	if diskPartitionCache.entries == nil {
		diskPartitionCache.entries = make(map[bool]diskPartitionCacheEntry)
	}
	diskPartitionCache.entries[all] = diskPartitionCacheEntry{stamp: stamp, parts: parts}
	diskPartitionCache.Unlock()
	return parts, nil
}

func resetDiskPartitionCacheForTest() {
	diskPartitionCache.Lock()
	diskPartitionCache.entries = nil
	diskPartitionCache.Unlock()
}

type DiskInfo struct {
	Total  uint64      `json:"total"`
	Used   uint64      `json:"used"`
	Mounts []DiskMount `json:"mounts,omitempty"`
	Valid  bool        `json:"-"`
}

type DiskMount struct {
	Device     string `json:"device,omitempty"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fstype,omitempty"`
	Total      uint64 `json:"total"`
	Used       uint64 `json:"used"`
}

func Disk() DiskInfo {
	diskinfo := DiskInfo{Valid: true}
	// 获取所有分区，使用 true 避免物理磁盘被 gopsutil 错误排除
	usage, err := cachedPartitions(true)
	if err != nil {
		diskinfo.Valid = false
		diskinfo.Total = 0
		diskinfo.Used = 0
	} else {
		// 如果指定了自定义挂载点，只统计指定的挂载点
		if flags.IncludeMountpoints != "" {
			includeMounts := strings.Split(flags.IncludeMountpoints, ";")
			for _, mountpoint := range includeMounts {
				mountpoint = strings.TrimSpace(mountpoint)
				if mountpoint != "" {
					u, err := diskUsageFn(mountpoint)
					if err != nil {
						diskinfo.Valid = false
						continue
					} else {
						diskinfo.Total += u.Total
						diskinfo.Used += u.Used
						diskinfo.Mounts = append(diskinfo.Mounts, DiskMount{
							Mountpoint: mountpoint, FSType: u.Fstype, Total: u.Total, Used: u.Used,
						})
					}
				}
			}
		} else {
			// 使用默认逻辑，排除临时文件系统和网络驱动器
			deviceMap := make(map[string]*disk.UsageStat)
			partMap := make(map[string]disk.PartitionStat)

			for _, part := range usage {
				if isPhysicalDisk(part) {
					u, err := diskUsageFn(part.Mountpoint)
					if err != nil {
						diskinfo.Valid = false
						continue
					}

					deviceID := part.Device
					// ZFS去重: 基于 pool 名称 (例如 pool/dataset -> pool)
					if strings.ToLower(part.Fstype) == "zfs" {
						if idx := strings.Index(deviceID, "/"); idx != -1 {
							deviceID = deviceID[:idx]
						}
					}

					// 如果该设备已存在，且当前挂载点的 Total 更大，则替换（处理 quota 等情况）
					// 否则保留现有的（通常我们希望统计物理 pool 的总量）
					if existing, ok := deviceMap[deviceID]; ok {
						if u.Total > existing.Total {
							deviceMap[deviceID] = u
							partMap[deviceID] = part
						}
					} else {
						deviceMap[deviceID] = u
						partMap[deviceID] = part
					}
				}
			}

			for deviceID, u := range deviceMap {
				diskinfo.Total += u.Total
				diskinfo.Used += u.Used
				part := partMap[deviceID]
				diskinfo.Mounts = append(diskinfo.Mounts, DiskMount{
					Device: part.Device, Mountpoint: part.Mountpoint, FSType: part.Fstype,
					Total: u.Total, Used: u.Used,
				})
			}
		}
	}
	sort.Slice(diskinfo.Mounts, func(i, j int) bool { return diskinfo.Mounts[i].Used > diskinfo.Mounts[j].Used })
	if len(diskinfo.Mounts) > 20 {
		diskinfo.Mounts = diskinfo.Mounts[:20]
	}
	diskinfo.Valid = diskinfo.Valid && diskinfo.Total > 0 && diskinfo.Used <= diskinfo.Total
	return diskinfo
}

// isPhysicalDisk 判断分区是否为物理磁盘
func isPhysicalDisk(part disk.PartitionStat) bool {
	// 对于LXC等基于loop的根文件系统，始终包含根挂载点
	if part.Mountpoint == "/" {
		return true
	}
	mountpoint := strings.ToLower(part.Mountpoint)
	// 排除挂载点
	var mountpointsToExcludePerfix = []string{
		"/tmp",
		"/var/tmp",
		"/dev",
		"/run",
		"/var/lib/containers",
		"/var/lib/docker",
		"/proc",
		"/sys",
		"/sys/fs/cgroup",
		"/etc/resolv.conf",
		"/etc/host", // /etc/hosts,/etc/hostname
		"/nix/store",
	}
	for _, mp := range mountpointsToExcludePerfix {
		if mountpoint == mp || strings.HasPrefix(mountpoint, mp) {
			return false
		}
	}

	fstype := strings.ToLower(part.Fstype)

	// 针对 Linux autofs：排除自动挂载的 trigger，真实文件系统会作为单独分区出现不会被排除。
	// 将 autofs 视为“非物理磁盘”可以避免重复统计容量。
	if fstype == "autofs" && !strings.HasPrefix(part.Device, "/dev/") {
		return false
	}

	// 针对 Linux 下通过 ntfs-3g 挂载的 NTFS 分区 (fuseblk)，这是实际物理磁盘，不应排除
	if fstype == "fuseblk" {
		return true
	}

	// Android 的 /sdcard 通过 FUSE (/dev/fuse) 挂载真实存储，不是网络文件系统。
	// 限定挂载点，避免将其他 FUSE 文件系统计入磁盘统计。
	if part.Device == "/dev/fuse" && fstype == "fuse" && mountpoint == "/sdcard" {
		return true
	}

	var fstypeToExclude = []string{
		"tmpfs",
		"devtmpfs",
		"udev",
		"nfs",
		"cifs",
		"smb",
		"vboxsf",
		"9p",
		"fuse",
		"overlay",
		"proc",
		"devpts",
		"sysfs",
		"cgroup",
		"mqueue",
		"hugetlbfs",
		"debugfs",
		"binfmt_misc",
		"securityfs",
		"nullfs",
	}
	for _, fs := range fstypeToExclude {
		if fstype == fs || strings.HasPrefix(fstype, fs) {
			return false
		}
	}
	// Windows 网络驱动器通常是映射盘符，但不容易通过fstype判断
	// 可以通过opts判断，Windows网络驱动通常有相关选项
	optsStr := strings.ToLower(strings.Join(part.Opts, ","))
	if strings.Contains(optsStr, "remote") || strings.Contains(optsStr, "network") {
		return false
	}

	// 虚拟内存
	if strings.HasPrefix(part.Device, "/dev/loop") {
		return false
	}

	return true
}

func DiskList() ([]string, error) {
	diskList := []string{}
	if flags.IncludeMountpoints != "" {
		includeMounts := strings.Split(flags.IncludeMountpoints, ";")
		for _, mountpoint := range includeMounts {
			mountpoint = strings.TrimSpace(mountpoint)
			if mountpoint != "" {
				diskList = append(diskList, mountpoint)
			}
		}
	} else {
		usage, err := cachedPartitions(true)
		if err != nil {
			return nil, err
		}

		// 同一物理设备只保留路径最短的根挂载点
		deviceMap := make(map[string]disk.PartitionStat)
		for _, part := range usage {
			if isPhysicalDisk(part) {
				deviceID := part.Device
				// ZFS去重: 基于 pool 名称
				if strings.ToLower(part.Fstype) == "zfs" {
					if idx := strings.Index(deviceID, "/"); idx != -1 {
						deviceID = deviceID[:idx]
					}
				}

				if existing, ok := deviceMap[deviceID]; ok {
					// 优先保留路径更短的挂载点 (e.g., /volume1 优于 /volume1/@appdata/...)
					if len(part.Mountpoint) < len(existing.Mountpoint) {
						deviceMap[deviceID] = part
					}
				} else {
					deviceMap[deviceID] = part
				}
			}
		}

		for _, part := range deviceMap {
			diskList = append(diskList, fmt.Sprintf("%s (%s)", part.Mountpoint, part.Fstype))
		}
	}
	return diskList, nil
}
