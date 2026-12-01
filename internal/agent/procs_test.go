package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/XAER/orbitale/internal/metrics"
)

const ctr = "4f1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9"

// fakeProc writes a minimal procfs: /stat plus pid/{stat,cmdline,cgroup}.
type fakeProc struct {
	t    *testing.T
	root string
}

func (f fakeProc) write(path, body string) {
	p := filepath.Join(f.root, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f fakeProc) total(ticks int) {
	// user nice system idle iowait irq softirq steal guest guest_nice
	f.write("stat", fmt.Sprintf("cpu  %d 0 0 0 0 0 0 0 999 999\ncpu0 1 2 3\n", ticks))
}

func (f fakeProc) proc(pid int, comm string, ticks int, cmdline, cgroup string) {
	fields := make([]string, 50)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[11] = fmt.Sprint(ticks - ticks/2) // utime
	fields[12] = fmt.Sprint(ticks / 2)       // stime
	fields[19] = fmt.Sprint(1000 + pid)      // starttime
	f.write(fmt.Sprintf("%d/stat", pid), fmt.Sprintf("%d (%s) %s", pid, comm, strings.Join(fields, " ")))
	f.write(fmt.Sprintf("%d/cmdline", pid), cmdline)
	f.write(fmt.Sprintf("%d/cgroup", pid), cgroup)
}

func TestProcTrackerGroupsAndRanks(t *testing.T) {
	f := fakeProc{t, t.TempDir()}
	f.total(10000)
	f.proc(10, "synofoto-face-e", 100, "/var/packages/SynologyPhotos/target/usr/bin/synofoto-face-extraction\x00--worker", "0::/system.slice\n")
	f.proc(11, "synofoto-face-e", 100, "/var/packages/SynologyPhotos/target/usr/bin/synofoto-face-extraction\x00", "")
	f.proc(20, "ffmpeg", 50, "ffmpeg\x00-i", "12:cpu:/docker/"+ctr+"\n")
	f.proc(30, "kworker/u8:2+btrfs-endio", 0, "", "")
	f.proc(40, "idle (thing)", 5, "", "")
	f.proc(50, "chrome-headless", 0, "/opt/chrome/chrome-headless-shell --type=renderer --lang en-US", "")
	f.write("self/stat", "not a pid")

	tr := &procTracker{root: f.root}
	if got := tr.Sample(8); got != nil {
		t.Fatalf("first call should only prime, got %v", got)
	}

	// 1000 ticks pass: face extraction uses 600 (two workers), ffmpeg 200,
	// the kworker 100, the last one 2 (0.2%, below the threshold).
	f.total(11000)
	f.proc(10, "synofoto-face-e", 400, "/var/packages/SynologyPhotos/target/usr/bin/synofoto-face-extraction\x00", "")
	f.proc(11, "synofoto-face-e", 400, "/var/packages/SynologyPhotos/target/usr/bin/synofoto-face-extraction\x00", "")
	f.proc(20, "ffmpeg", 250, "ffmpeg\x00-i", "12:cpu:/docker/"+ctr+"\n")
	f.proc(30, "kworker/u8:2+btrfs-endio", 100, "", "")
	f.proc(40, "idle (thing)", 7, "", "")
	f.proc(50, "chrome-headless", 10, "/opt/chrome/chrome-headless-shell --type=renderer --lang en-US", "")

	got := tr.Sample(8)
	want := []ProcShare{
		{Name: "synofoto-face-extraction", Percent: 60},
		{Name: "ffmpeg", Container: ctr, Percent: 20},
		{Name: "kworker (btrfs-endio)", Percent: 10},
		{Name: "chrome-headless-shell", Percent: 1},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if got := tr.Sample(2); len(got) != 0 {
		t.Fatalf("no ticks passed, want nothing, got %v", got)
	}

	samples := procSamples(want[:2], map[string]string{ctr: "jellyfin"})
	if samples[1].Metric != metrics.ProcCPUPercent || samples[1].Labels["container"] != "jellyfin" || samples[1].Labels["proc"] != "ffmpeg" || samples[1].Value != 20 {
		t.Fatalf("bad sample %+v", samples[1])
	}
	if _, ok := samples[0].Labels["container"]; ok {
		t.Fatalf("host process should have no container label: %+v", samples[0])
	}
	if s := procSamples([]ProcShare{{Name: "a=b,c", Percent: 1}}, nil); s[0].Labels["proc"] != "a b c" {
		t.Fatalf("label separators must be replaced: %+v", s[0])
	}
	if s := procSamples([]ProcShare{{Name: "x", Container: ctr, Percent: 1.26}}, nil); s[0].Labels["container"] != ctr[:12] || s[0].Value != 1.3 {
		t.Fatalf("unknown container should use the short id: %+v", s[0])
	}
}

func TestProcTrackerLimitAndPidReuse(t *testing.T) {
	f := fakeProc{t, t.TempDir()}
	f.total(0)
	for i := 1; i <= 5; i++ {
		f.proc(i, fmt.Sprintf("p%d", i), 0, "", "")
	}
	tr := &procTracker{root: f.root}
	tr.Sample(3)
	f.total(1000)
	for i := 1; i <= 5; i++ {
		f.proc(i, fmt.Sprintf("p%d", i), 10*i, "", "")
	}
	got := tr.Sample(3)
	if len(got) != 3 || got[0].Name != "p5" || got[2].Name != "p3" {
		t.Fatalf("want the 3 busiest, got %v", got)
	}

	// pid 5 is reused by a new process: its ticks are not a delta.
	f.total(2000)
	f.write("5/stat", "5 (new) S "+strings.Repeat("0 ", 10)+"900 0 "+strings.Repeat("0 ", 6)+"99999 0 0")
	got = tr.Sample(8)
	for _, p := range got {
		if p.Name == "new" {
			t.Fatalf("a reused pid must start from zero, got %v", got)
		}
	}
}

func TestParseStatAndGroupName(t *testing.T) {
	name, ticks, start, ok := parseStat("42 (a) b) R 1 2 3 4 5 6 7 8 9 10 30 12 13 14 15 16 17 18 777 20")
	if !ok || name != "a) b" || ticks != 42 || start != 777 {
		t.Fatalf("got %q %d %d %v", name, ticks, start, ok)
	}
	if _, _, _, ok := parseStat("garbage"); ok {
		t.Fatal("garbage parsed")
	}
	for in, want := range map[string]string{
		"ksoftirqd/3":              "ksoftirqd",
		"migration/12":             "migration",
		"kworker/u8:2+btrfs-endio": "kworker (btrfs-endio)",
		"kworker/3:1H":             "kworker",
		"nginx":                    "nginx",
		"php-fpm: pool www":        "php-fpm: pool www",
	} {
		if got := groupName(in); got != want {
			t.Errorf("groupName(%q) = %q, want %q", in, got, want)
		}
	}
}
