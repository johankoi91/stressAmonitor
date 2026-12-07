package monitor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Stand in for host procfs; no worker or active task is involved.
func TestHostServicesAndRecycledPID(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"sys/kernel/random", "675", "676"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("sys/kernel/random/boot_id", "boot-1")
	stat := func(pid int, name string, start, ticks int) {
		write(fmt.Sprintf("%d/stat", pid), fmt.Sprintf("%d (%s) S 1 2 3 4 5 6 7 8 9 10 %d 10 0 0 1 0 4 0 %d 0", pid, name, ticks, start))
	}
	stat(675, "db (worker)", 123, 100)
	stat(676, "nginx", 130, 20)
	sampler := procSampler{root: root}
	h := ProcessHistory{}
	now := time.Now()
	h.Add("B", sampler.read(now))
	stat(675, "db (worker)", 123, 6100)
	sample := sampler.read(now.Add(30 * time.Second))
	h.Add("B", sample)
	page := h.Read("B", "", 1, now.UnixMilli(), sample.At)
	if page.Total != 2 || page.Rows[0].Name != "db (worker)" || page.Rows[0].Values[0] != nil || *page.Rows[0].Values[1] != 200 {
		t.Fatalf("unexpected series: %+v", page)
	}
	stat(675, "api", 999, 10)
	h.Add("B", sampler.read(now.Add(time.Minute)))
	page = h.Read("B", "675", 1, now.UnixMilli(), now.Add(time.Minute).UnixMilli())
	if page.Total != 2 || page.Rows[0].Key == page.Rows[1].Key || page.Rows[0].Values[2] != nil || page.Rows[1].Values[2] != nil {
		t.Fatalf("recycled pid merged: %+v", page)
	}
}

func TestProcessHistoryKeepsOneHourAtTenSecondCadence(t *testing.T) {
	var h ProcessHistory
	end := time.Now().Truncate(time.Second)
	for at := end.Add(-2 * time.Hour); !at.After(end); at = at.Add(ProcessInterval) {
		h.Add("B", ProcessSnapshot{At: at.UnixMilli()})
	}
	times := h.Read("B", "", 1, 0, end.UnixMilli()).Times
	if len(times) != 360 || times[0] != end.Add(-time.Hour+10*time.Second).UnixMilli() || times[len(times)-1] != end.UnixMilli() {
		t.Fatalf("expected the most recent hour of ten-second samples, got %d points", len(times))
	}
}
