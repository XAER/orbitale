package agent

import (
	"testing"

	"github.com/shirou/gopsutil/v4/disk"
)

func TestSkipFS(t *testing.T) {
	for _, c := range []struct {
		goos string
		p    disk.PartitionStat
		skip bool
	}{
		{"darwin", disk.PartitionStat{Mountpoint: "/", Fstype: "apfs", Opts: []string{"ro"}}, false},
		{"darwin", disk.PartitionStat{Mountpoint: "/dev", Fstype: "devfs"}, true},
		{"darwin", disk.PartitionStat{Mountpoint: "/System/Volumes/Data", Fstype: "apfs"}, true},
		{"darwin", disk.PartitionStat{Mountpoint: "/Volumes/Backup", Fstype: "apfs", Opts: []string{"rw"}}, false},
		{"darwin", disk.PartitionStat{Mountpoint: "/Volumes/Installer", Fstype: "hfs", Opts: []string{"ro"}}, true},
		{"linux", disk.PartitionStat{Mountpoint: "/", Fstype: "ext4"}, false},
		{"linux", disk.PartitionStat{Mountpoint: "/run", Fstype: "tmpfs"}, true},
	} {
		if got := skipFSOn(c.goos, c.p); got != c.skip {
			t.Errorf("%s %s: skip = %v, want %v", c.goos, c.p.Mountpoint, got, c.skip)
		}
	}
}
