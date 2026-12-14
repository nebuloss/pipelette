// Package health reads the pipelette process's own health for the admin
// UI's overview, as claudication's memlimit does: memory resident against
// the limit the process runs under (GOMEMLIMIT, else its cgroup's), the Go
// heap, goroutines, and the room left where the state database lives.
//
// It reads the process's own entries under /proc/self and its cgroup's
// memory limit under /sys/fs/cgroup, read only; nothing else of the host
// (DECISIONS.md, "Health on the overview").
package health

import (
	"math"
	"os"
	"path"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
)

// Snapshot is the process's health now.
type Snapshot struct {
	// RSS is the memory resident now; 0 when it cannot be read (not Linux).
	RSS int64 `json:"rss_bytes"`
	// Limit is the most it may use: GOMEMLIMIT, else its cgroup's
	// memory.max; 0 when none is known.
	Limit int64 `json:"limit_bytes"`
	// LimitFrom says where Limit comes from: "GOMEMLIMIT", "cgroup" or "".
	LimitFrom string `json:"limit_from,omitempty"`
	// HeapInUse is the Go heap in use; HeapIdle what it holds unused and
	// has not given back.
	HeapInUse  uint64 `json:"heap_in_use_bytes"`
	HeapIdle   uint64 `json:"heap_idle_bytes"`
	Goroutines int    `json:"goroutines"`
	GCCycles   uint32 `json:"gc_cycles"`
	GoVersion  string `json:"go_version"`
	CPUs       int    `json:"cpus"`
	// DiskFree and DiskTotal are of the file system holding the state
	// directory; 0 when unknown.
	DiskFree  uint64 `json:"disk_free_bytes"`
	DiskTotal uint64 `json:"disk_total_bytes"`
}

// Read takes a snapshot; stateDir is where the database lives.
func Read(stateDir string) Snapshot {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	s := Snapshot{
		RSS:        rss(),
		HeapInUse:  m.HeapInuse,
		HeapIdle:   m.HeapIdle - m.HeapReleased,
		Goroutines: runtime.NumGoroutine(),
		GCCycles:   m.NumGC,
		GoVersion:  runtime.Version(),
		CPUs:       runtime.NumCPU(),
	}
	if l := debug.SetMemoryLimit(-1); l != math.MaxInt64 && l > 0 {
		s.Limit, s.LimitFrom = l, "GOMEMLIMIT"
	} else if l := cgroupLimit(); l > 0 {
		s.Limit, s.LimitFrom = l, "cgroup"
	}
	if stateDir != "" {
		var fs syscall.Statfs_t
		if syscall.Statfs(stateDir, &fs) == nil {
			s.DiskFree = fs.Bavail * uint64(fs.Bsize)
			s.DiskTotal = fs.Blocks * uint64(fs.Bsize)
		}
	}
	return s
}

// rss reads the resident set from /proc/self/statm (its second field, in
// pages).
func rss() int64 {
	b, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0
	}
	pages, err := strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		return 0
	}
	return pages * int64(os.Getpagesize())
}

// cgroupLimit is the memory limit of the process's cgroup (v2: the
// nearest memory.max that sets one, walking up; v1: memory.limit_in_bytes);
// 0 for none.
func cgroupLimit() int64 {
	b, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if p, ok := strings.CutPrefix(line, "0::"); ok {
			for dir := path.Clean(p); ; dir = path.Dir(dir) {
				if n := limitIn("/sys/fs/cgroup" + dir + "/memory.max"); n > 0 {
					return n
				}
				if dir == "/" || dir == "." {
					break
				}
			}
		}
	}
	return limitIn("/sys/fs/cgroup/memory/memory.limit_in_bytes")
}

func limitIn(file string) int64 {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0
	}
	v := strings.TrimSpace(string(b))
	n, err := strconv.ParseInt(v, 10, 64)
	if v == "max" || err != nil || n <= 0 || n > math.MaxInt64/2 {
		return 0
	}
	return n
}
