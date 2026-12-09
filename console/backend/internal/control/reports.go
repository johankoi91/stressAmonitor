package control

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"rtcstress/internal/monitor"
	"rtcstress/internal/scenario"
)

const reportInterval = 10 * time.Second

var reportID = regexp.MustCompile(`^run-[0-9]{8}-[0-9]{6}-[a-f0-9]{12}(\.[0-9]+)?$`)

type reportHeader struct {
	Format   string     `json:"format"`
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Host     string     `json:"host"`
	HostName string     `json:"hostName,omitempty"`
	IP       string     `json:"ip"`
	Start    time.Time  `json:"start"`
	End      *time.Time `json:"end,omitempty"`
	State    string     `json:"state"`
	Interval int        `json:"intervalSeconds"`
	Error    string     `json:"error,omitempty"`
}
type reportSample struct {
	Time     time.Time `json:"time"`
	CPU      *float64  `json:"cpu"`
	Memory   *float64  `json:"mem"`
	TX       *float64  `json:"tx"`
	RX       *float64  `json:"rx"`
	Channels int       `json:"channels"`
	Users    int       `json:"users"`
}
type reportRecorder struct {
	header reportHeader
	file   *os.File
	last   time.Time
	err    error
}

type taskReports struct {
	evidence   reportEvidence
	targets    []*reportRecorder
	stop, done chan struct{}
}

func (t *ClusterTransport) reportTelemetry(id string) (monitor.Sample, bool) {
	return t.Hub.Telemetry.Latest(id)
}
func (m *Manager) newReport(r *runState, hosts []scenario.Host, nodes []NodeState) (*taskReports, error) {
	group := &taskReports{stop: make(chan struct{}), done: make(chan struct{})}
	seen := make(map[string]bool)
	for _, target := range r.task.Config.ReportNodeIDs {
		if seen[target] {
			continue
		}
		seen[target] = true
		id := r.task.ID
		if len(group.targets) != 0 {
			id = fmt.Sprintf("%s.%d", id, len(group.targets)+1)
		}
		rec, err := m.openHostReport(r, id, target, hosts, nodes)
		if err != nil {
			for _, prev := range group.targets {
				prev.file.Close()
				os.Remove(prev.file.Name())
				os.Remove(filepath.Join(m.dataDir, "reports", prev.header.ID+".json"))
			}
			return nil, err
		}
		group.targets = append(group.targets, rec)
	}
	return group, nil
}

func (m *Manager) openHostReport(r *runState, id, target string, hosts []scenario.Host, nodes []NodeState) (*reportRecorder, error) {
	online := false
	for _, n := range nodes {
		if n.ID == target {
			online = n.Online
			break
		}
	}
	if !online {
		return nil, fmt.Errorf("报告目标机器 %s 未接入或已离线，请重新选择", target)
	}
	header := reportHeader{Format: "rtc-host-report-v1", ID: id, Name: r.task.Name, Start: r.task.CreatedAt, Host: target, State: "recording", Interval: int(reportInterval / time.Second)}
	for _, h := range hosts {
		if h.ID == target {
			header.IP = h.Address
			header.HostName = h.Name
			break
		}
	}
	dir := filepath.Join(m.dataDir, "reports")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	base := filepath.Join(dir, header.ID)
	file, err := os.OpenFile(base+".jsonl", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	rec := &reportRecorder{header: header, file: file}
	// Capture the initial zero load before execution can deliver SDK connection events.
	rec.append(m.resourcePoint(target, header.Start))
	err = rec.err
	if err == nil {
		err = writeJSON(base+".json", header)
	}
	if err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, err
	}
	return rec, nil
}

func scaled(value *float64, divisor float64) *float64 {
	if value == nil {
		return nil
	}
	result := *value / divisor
	return &result
}

func (m *Manager) appendReportPoints(r *runState, at time.Time) {
	m.mu.Lock()
	members := map[string]struct{}{}
	channels := map[string]struct{}{}
	for key, connected := range r.connected {
		if !connected {
			continue
		}
		_, member, _ := strings.Cut(key, "/")
		channel, _, _ := strings.Cut(member, "/")
		members[member] = struct{}{}
		channels[channel] = struct{}{}
	}
	m.mu.Unlock()
	for _, rec := range r.report.targets {
		point := m.resourcePoint(rec.header.Host, at)
		point.Users, point.Channels = len(members), len(channels)
		rec.append(point)
	}
}
func (m *Manager) resourcePoint(node string, at time.Time) reportSample {
	point := reportSample{Time: at}
	if source, ok := m.transport.(interface {
		reportTelemetry(string) (monitor.Sample, bool)
	}); ok {
		s, ok := source.reportTelemetry(node)
		age := at.Sub(time.UnixMilli(s.At))
		if ok && age >= 0 && age <= reportInterval {
			point.CPU = s.CPU
			point.Memory = scaled(s.MemoryUsed, 1<<30)
			point.TX = scaled(s.TransmitBPS, 1e6)
			point.RX = scaled(s.ReceiveBPS, 1e6)
		}
	}
	return point
}
func (r *reportRecorder) append(sample reportSample) {
	if r.err != nil || (!r.last.IsZero() && sample.Time.UnixMilli() <= r.last.UnixMilli()) {
		return
	}
	r.err = json.NewEncoder(r.file).Encode(sample)
	r.last = sample.Time
}
func (m *Manager) recordReport(r *runState) {
	rec := r.report
	defer close(rec.done)
	ticker := time.NewTicker(reportInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.appendReportPoints(r, time.Now().UTC())
		case <-rec.stop:
			return
		}
	}
}
func (m *Manager) finishReport(r *runState, at time.Time, state string) {
	m.appendReportPoints(r, at)
	m.mu.Lock()
	quality := r.report.evidence.summarize(at.Sub(r.task.CreatedAt), len(r.processes))
	m.mu.Unlock()
	if err := writeJSON(filepath.Join(m.dataDir, "reports", r.task.ID+".quality.json"), quality); err != nil {
		log.Printf("保存音频质量报告 %s: %v", r.task.ID, err)
		for _, rec := range r.report.targets {
			rec.header.Error = "音频质量报告写入失败"
		}
	}
	for _, rec := range r.report.targets {
		m.finishHostReport(rec, at, state)
	}
}

func (m *Manager) finishHostReport(rec *reportRecorder, at time.Time, state string) {
	if err := rec.file.Close(); rec.err == nil {
		rec.err = err
	}
	rec.header.End = &at
	rec.header.State = state
	if rec.err != nil {
		rec.header.Error = "报告采样写入失败"
		log.Printf("报告 %s: %v", rec.header.ID, rec.err)
	}
	if err := writeJSON(filepath.Join(m.dataDir, "reports", rec.header.ID+".json"), rec.header); err != nil {
		log.Printf("保存报告 %s 结束状态: %v", rec.header.ID, err)
	}
}

func (m *Manager) reportHeader(id string) (reportHeader, error) {
	var h reportHeader
	if !reportID.MatchString(id) {
		return h, os.ErrNotExist
	}
	data, err := os.ReadFile(filepath.Join(m.dataDir, "reports", id+".json"))
	if err != nil {
		return h, err
	}
	if err = json.Unmarshal(data, &h); err != nil {
		return h, err
	}
	if h.End == nil {
		m.mu.Lock()
		taskID, _, _ := strings.Cut(id, ".")
		active := m.active == taskID
		m.mu.Unlock()
		if !active {
			h.State = "interrupted"
		}
	}
	return h, nil
}
func (h *HTTP) reportRoutes(mux *http.ServeMux) {
	m := h.Manager
	mux.HandleFunc("GET /api/reports", func(w http.ResponseWriter, r *http.Request) {
		files, err := os.ReadDir(filepath.Join(m.dataDir, "reports"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			reply(w, 500, map[string]string{"error": "读取报告目录失败"})
			return
		}
		rows := []reportHeader{}
		for _, f := range files {
			id, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || !reportID.MatchString(id) {
				continue
			}
			header, err := m.reportHeader(id)
			if err != nil {
				reply(w, 500, map[string]string{"error": "读取报告索引失败"})
				return
			}
			rows = append(rows, header)
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Start.Equal(rows[j].Start) {
				return rows[i].ID < rows[j].ID
			}
			return rows[i].Start.After(rows[j].Start)
		})
		reply(w, 200, rows)
	})
	mux.HandleFunc("GET /api/reports/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		header, err := m.reportHeader(id)
		if errors.Is(err, os.ErrNotExist) {
			reply(w, 404, map[string]string{"error": "未找到报告"})
			return
		}
		if err != nil {
			reply(w, 500, map[string]string{"error": "读取报告信息失败"})
			return
		}
		if header.State == "recording" {
			reply(w, 409, map[string]string{"error": "任务正在采样，结束后可查看报告"})
			return
		}
		samples, err := m.readReportSamples(id, header.State == "interrupted")
		if err != nil {
			reply(w, 500, map[string]string{"error": "读取报告采样失败"})
			return
		}
		if header.End == nil {
			header.End = &samples[len(samples)-1].Time
		}
		// The primary host archive owns the task-wide measurements.
		var quality *audioReport
		if !strings.Contains(id, ".") {
			data, readErr := os.ReadFile(filepath.Join(m.dataDir, "reports", id+".quality.json"))
			if readErr == nil {
				readErr = json.Unmarshal(data, &quality)
			}
			if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
				reply(w, 500, map[string]string{"error": "读取音频质量报告失败"})
				return
			}
		}
		reply(w, 200, struct {
			reportHeader
			Quality *audioReport   `json:"quality,omitempty"`
			Samples []reportSample `json:"samples"`
		}{header, quality, samples})
	})
}
func (m *Manager) readReportSamples(id string, interrupted bool) ([]reportSample, error) {
	file, err := os.Open(filepath.Join(m.dataDir, "reports", id+".jsonl"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	rows := []reportSample{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var row reportSample
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			if interrupted && !scanner.Scan() {
				break
			}
			return nil, err
		}
		rows = append(rows, row)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("报告 %s 无完整采样", id)
	}
	return rows, nil
}
