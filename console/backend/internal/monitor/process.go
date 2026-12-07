package monitor

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ProcessInterval = 10 * time.Second
const processRetention = time.Hour
const processHistorySlots = int(processRetention/ProcessInterval) + 1
const processPageSize = 12

type ProcessCPU struct {
	PID   int      `json:"pid"`
	Start uint64   `json:"start"`
	Name  string   `json:"name"`
	CPU   *float64 `json:"cpu"`
}
type ProcessSnapshot struct {
	At    int64        `json:"at"`
	Boot  string       `json:"boot"`
	Rows  []ProcessCPU `json:"rows"`
	Error string       `json:"error,omitempty"`
}
type processID struct {
	pid   int
	start uint64
}
type procSampler struct {
	root     string
	last     time.Time
	previous map[processID]uint64
	boot     string
}

// Linux /proc/PID/stat counts the process's threads, excluding child processes.
// comm may contain spaces and right parentheses.
func parseProcessStat(raw string) (ProcessCPU, uint64, bool) {
	left, right := strings.IndexByte(raw, '('), strings.LastIndexByte(raw, ')')
	if left < 1 || right <= left {
		return ProcessCPU{}, 0, false
	}
	pid, e1 := strconv.Atoi(strings.TrimSpace(raw[:left]))
	fields := strings.Fields(raw[right+1:])
	if len(fields) < 20 || e1 != nil {
		return ProcessCPU{}, 0, false
	}
	user, e2 := strconv.ParseUint(fields[11], 10, 64)
	system, e3 := strconv.ParseUint(fields[12], 10, 64)
	start, e4 := strconv.ParseUint(fields[19], 10, 64)
	return ProcessCPU{PID: pid, Name: raw[left+1 : right], Start: start}, user + system, e2 == nil && e3 == nil && e4 == nil
}

func (p *procSampler) read(now time.Time) ProcessSnapshot {
	out := ProcessSnapshot{At: now.UnixMilli()}
	boot, err := os.ReadFile(filepath.Join(p.root, "sys/kernel/random/boot_id"))
	if err != nil {
		out.Error = "无法读取宿主机启动标识"
		return out
	}
	out.Boot = strings.TrimSpace(string(boot))
	files, err := os.ReadDir(p.root)
	if err != nil {
		out.Error = "无法读取宿主机进程目录"
		return out
	}
	next := make(map[processID]uint64)
	elapsed := now.Sub(p.last).Seconds()
	missed := false
	for _, entry := range files {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(p.root, entry.Name(), "stat"))
		if err != nil {
			if !os.IsNotExist(err) {
				missed = true
			}
			continue
		}
		row, ticks, ok := parseProcessStat(string(raw))
		if !ok || row.PID != pid {
			missed = true
			continue
		}
		id := processID{pid, row.Start}
		if old, ok := p.previous[id]; ok && out.Boot == p.boot && elapsed > 0 && ticks >= old {
			// The supported linux/amd64 target exposes 100 USER_HZ ticks/s.
			cpu := float64(ticks-old) / elapsed
			row.CPU = &cpu
		}
		next[id] = ticks
		out.Rows = append(out.Rows, row)
	}
	if missed {
		out.Error = "部分进程的 CPU 计数不可读"
	}
	p.previous, p.last, p.boot = next, now, out.Boot
	return out
}

func RunProcessCPU(ctx context.Context, consume func(ProcessSnapshot)) {
	sampler := procSampler{root: "/host/proc"}
	if _, err := os.Stat("/host"); os.IsNotExist(err) {
		sampler.root = "/proc"
	}
	ticker := time.NewTicker(ProcessInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		consume(sampler.read(time.Now()))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type ProcessHistory struct {
	mu    sync.RWMutex
	nodes map[string][]ProcessSnapshot
}

func (h *ProcessHistory) Add(node string, s ProcessSnapshot) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.nodes == nil {
		h.nodes = make(map[string][]ProcessSnapshot)
	}
	hist := h.nodes[node]
	if len(hist) > 0 && s.At <= hist[len(hist)-1].At {
		return
	}
	cut := sort.Search(len(hist), func(i int) bool { return hist[i].At > s.At-processRetention.Milliseconds() })
	if len(hist)-cut >= processHistorySlots {
		cut = len(hist) - processHistorySlots + 1
	}
	clear(hist[:cut])
	h.nodes[node] = append(hist[cut:], s)
}

type ProcessTimeline struct {
	PID    int        `json:"pid"`
	Name   string     `json:"name"`
	Key    string     `json:"key"`
	Values []*float64 `json:"values"`
}
type ProcessPage struct {
	Times []int64           `json:"times"`
	Rows  []ProcessTimeline `json:"rows"`
	Total int               `json:"total"`
	Page  int               `json:"page"`
	Error string            `json:"error,omitempty"`
}
type instance struct {
	boot string
	processID
}

func (h *ProcessHistory) Read(node, search string, page int, after, until int64) ProcessPage {
	h.mu.RLock()
	// Snapshot rows are immutable once published.
	hist := append([]ProcessSnapshot(nil), h.nodes[node]...)
	h.mu.RUnlock()
	out := ProcessPage{Rows: []ProcessTimeline{}, Times: []int64{}, Page: 1}
	from := sort.Search(len(hist), func(i int) bool { return hist[i].At >= after })
	to := sort.Search(len(hist), func(i int) bool { return hist[i].At > until })
	hist = hist[from:to]
	if len(hist) == 0 {
		return out
	}
	out.Error = hist[len(hist)-1].Error
	match := strings.ToLower(search)
	type seen struct {
		id  instance
		row ProcessCPU
		at  int64
	}
	index := make(map[instance]seen)
	for _, snap := range hist {
		out.Times = append(out.Times, snap.At)
		for _, row := range snap.Rows {
			if match != "" && !strings.Contains(strings.ToLower(row.Name), match) && !strings.Contains(strconv.Itoa(row.PID), match) {
				continue
			}
			id := instance{snap.Boot, processID{row.PID, row.Start}}
			index[id] = seen{id, row, snap.At}
		}
	}
	list := make([]seen, 0, len(index))
	for _, p := range index {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.at != b.at {
			return a.at > b.at
		}
		if a.row.CPU != nil && b.row.CPU != nil && *a.row.CPU != *b.row.CPU {
			return *a.row.CPU > *b.row.CPU
		}
		if (a.row.CPU == nil) != (b.row.CPU == nil) {
			return a.row.CPU != nil
		}
		return a.row.PID < b.row.PID
	})
	out.Total = len(list)
	out.Page = max(1, min(page, (len(list)+processPageSize-1)/processPageSize))
	first := (out.Page - 1) * processPageSize
	selected := make(map[instance]int)
	for _, item := range list[first:min(first+processPageSize, len(list))] {
		selected[item.id] = len(out.Rows)
		key := item.id.boot + "/" + strconv.Itoa(item.row.PID) + "/" + strconv.FormatUint(item.row.Start, 10)
		out.Rows = append(out.Rows, ProcessTimeline{item.row.PID, item.row.Name, key, make([]*float64, len(hist))})
	}
	for i, snap := range hist {
		for _, row := range snap.Rows {
			if j, ok := selected[instance{snap.Boot, processID{row.PID, row.Start}}]; ok {
				out.Rows[j].Values[i] = row.CPU
			}
		}
	}
	return out
}
