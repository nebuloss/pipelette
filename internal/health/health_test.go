package health

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRead(t *testing.T) {
	s := Read(t.TempDir())
	if s.Goroutines < 1 || s.HeapInUse == 0 || s.GoVersion == "" || s.CPUs < 1 {
		t.Errorf("snapshot %+v", s)
	}
	if runtime.GOOS == "linux" && (s.RSS <= 0 || s.DiskTotal == 0 || s.DiskFree > s.DiskTotal) {
		t.Errorf("linux figures %+v", s)
	}
}

func TestLimitIn(t *testing.T) {
	dir := t.TempDir()
	for content, want := range map[string]int64{"max\n": 0, "536870912\n": 536870912, "9223372036854771712\n": 0, "junk": 0} {
		f := filepath.Join(dir, "memory.max")
		os.WriteFile(f, []byte(content), 0o600)
		if got := limitIn(f); got != want {
			t.Errorf("%q: %d, want %d", content, got, want)
		}
	}
	if limitIn(filepath.Join(dir, "none")) != 0 {
		t.Error("missing file")
	}
}
