package agent

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/XAER/orbitale/internal/metrics"
)

// minProcShare is the smallest share of the machine's CPU, in percent, that
// a process group needs to be reported. Below it a group is noise.
const minProcShare = 0.5

// procTracker turns /proc into per-process CPU shares between two calls.
// Processes are grouped by name and container, so the 20 workers of one
// program show as one line. It reads procfs directly (HOST_PROC aware) and
// finds nothing on systems without it.
type procTracker struct {
	root      string
	prevTotal uint64
	prev      map[procKey]uint64 // ticks used so far, per process
	meta      map[procKey]procMeta
}

// procKey tells processes apart even when a pid is reused.
type procKey struct {
	pid   int
	start uint64
}

type procMeta struct {
	name      string
	container string // Docker container id, empty for host processes
}

// ProcShare is one group's share of the whole machine's CPU, in percent
// (100 = every core busy), the same scale as cpu_usage_percent.
type ProcShare struct {
	Name      string
	Container string
	Percent   float64
}

func newProcTracker() *procTracker {
	root := os.Getenv("HOST_PROC")
	if root == "" {
		root = "/proc"
	}
	return &procTracker{root: root}
}

// totalTicks sums the jiffies of the "cpu" line of /proc/stat (guest time is
// already counted in user and nice).
func totalTicks(root string) (uint64, bool) {
	b, err := os.ReadFile(filepath.Join(root, "stat"))
	if err != nil {
		return 0, false
	}
	line, _, _ := bytes.Cut(b, []byte{'\n'})
	f := strings.Fields(string(line))
	if len(f) < 5 || f[0] != "cpu" {
		return 0, false
	}
	var sum uint64
	for i, s := range f[1:] {
		if i >= 8 {
			break
		}
		n, _ := strconv.ParseUint(s, 10, 64)
		sum += n
	}
	return sum, true
}

// parseStat reads name, used ticks (utime+stime) and start time from the
// text of /proc/<pid>/stat. The name sits in parentheses and may itself
// contain spaces or parentheses, so the fields are read after the last ')'.
func parseStat(s string) (name string, ticks, start uint64, ok bool) {
	open := strings.IndexByte(s, '(')
	closing := strings.LastIndexByte(s, ')')
	if open < 0 || closing < open {
		return "", 0, 0, false
	}
	name = s[open+1 : closing]
	f := strings.Fields(s[closing+1:])
	// f[0] is field 3 (state); utime is field 14, stime 15, starttime 22.
	if len(f) < 20 {
		return "", 0, 0, false
	}
	ut, err1 := strconv.ParseUint(f[11], 10, 64)
	st, err2 := strconv.ParseUint(f[12], 10, 64)
	start, err3 := strconv.ParseUint(f[19], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", 0, 0, false
	}
	return name, ut + st, start, true
}

var digitsSuffix = regexp.MustCompile(`/[0-9:u]+$`)

// groupName folds per-CPU kernel threads into one name: ksoftirqd/3 becomes
// ksoftirqd, and kworker/u8:2+btrfs-endio becomes kworker (btrfs-endio), which
// still says what the kernel was busy with.
func groupName(name string) string {
	if rest, ok := strings.CutPrefix(name, "kworker/"); ok {
		if _, wq, found := strings.Cut(rest, "+"); found && wq != "" {
			return "kworker (" + wq + ")"
		}
		return "kworker"
	}
	return digitsSuffix.ReplaceAllString(name, "")
}

var containerID = regexp.MustCompile(`[0-9a-f]{64}`)

// readMeta reads a process's display name and container. The kernel keeps
// only 15 characters of a program's name, so a cut name is completed from
// the command line when that one starts the same way.
func (t *procTracker) readMeta(pid int, comm string) procMeta {
	dir := filepath.Join(t.root, strconv.Itoa(pid))
	m := procMeta{name: groupName(comm)}
	if len(comm) == 15 {
		if b, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil && len(b) > 0 {
			// Some programs (Chrome, nginx workers) rewrite their whole
			// command line into argv[0]: keep only the program part.
			arg0, _, _ := bytes.Cut(b, []byte{0})
			if f := strings.Fields(string(arg0)); len(f) > 0 {
				arg0 = []byte(f[0])
			}
			base := filepath.Base(string(arg0))
			if strings.HasPrefix(base, comm) {
				m.name = base
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "cgroup")); err == nil {
		m.container = containerID.FindString(string(b))
	}
	return m
}

// Sample returns the groups using at least minProcShare of the CPU since
// the previous call, busiest first, at most limit of them. The first call
// only primes the counters and returns nothing.
func (t *procTracker) Sample(limit int) []ProcShare {
	total, ok := totalTicks(t.root)
	if !ok {
		return nil
	}
	entries, err := os.ReadDir(t.root)
	if err != nil {
		return nil
	}
	cur := make(map[procKey]uint64, len(t.prev))
	meta := make(map[procKey]procMeta, len(t.meta))
	type group struct{ name, container string }
	used := map[group]uint64{}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(t.root, e.Name(), "stat"))
		if err != nil {
			continue // exited meanwhile
		}
		comm, ticks, start, ok := parseStat(string(b))
		if !ok {
			continue
		}
		k := procKey{pid, start}
		cur[k] = ticks
		m, known := t.meta[k]
		if !known {
			m = t.readMeta(pid, comm)
		}
		meta[k] = m
		if prev, seen := t.prev[k]; seen && ticks > prev {
			used[group{m.name, m.container}] += ticks - prev
		}
	}
	primed := t.prev != nil && total > t.prevTotal
	span := total - t.prevTotal
	t.prev, t.meta, t.prevTotal = cur, meta, total
	if !primed {
		return nil
	}
	var out []ProcShare
	for g, ticks := range used {
		p := 100 * float64(ticks) / float64(span)
		if p < minProcShare {
			continue
		}
		out = append(out, ProcShare{Name: g.name, Container: g.container, Percent: min(p, 100)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Percent != out[j].Percent {
			return out[i].Percent > out[j].Percent
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// labelSafe drops the characters that separate labels in the store.
var labelSafe = strings.NewReplacer(",", " ", "=", " ")

// procSamples turns shares into samples, naming containers when the Docker
// socket told us their names.
func procSamples(shares []ProcShare, names map[string]string) []metrics.Sample {
	out := make([]metrics.Sample, 0, len(shares))
	for _, s := range shares {
		name := labelSafe.Replace(s.Name)
		if r := []rune(name); len(r) > 64 {
			name = string(r[:64])
		}
		l := map[string]string{"proc": name}
		if s.Container != "" {
			c := names[s.Container]
			if c == "" {
				c = s.Container[:12]
			}
			l["container"] = c
		}
		out = append(out, metrics.Sample{Metric: metrics.ProcCPUPercent, Value: float64(int(s.Percent*10+0.5)) / 10, Labels: l})
	}
	return out
}
