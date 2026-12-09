package control

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rtcstress/internal/monitor"
	"rtcstress/internal/scenario"
	"rtcstress/internal/worker"
)

type reportTestTransport struct {
	*distributedTransport
	sample monitor.Sample
}

func (t *reportTestTransport) Nodes() []NodeState {
	return []NodeState{{ID: "A", Online: true, Mode: "local", Address: "127.0.0.1"}, {ID: "E", Online: true, Address: "127.0.0.5"}}
}
func (t *reportTestTransport) reportTelemetry(node string) (monitor.Sample, bool) {
	if node == "E" {
		sample := t.sample
		sample.TransmitBPS, sample.ReceiveBPS = nil, sample.TransmitBPS
		return sample, true
	}
	return t.sample, node == "A"
}
func TestReportCapturesTargetAndSurvivesRestart(t *testing.T) {
	metric := float64(1 << 30)
	rate := float64(3500000)
	transport := &reportTestTransport{&distributedTransport{epochs: map[string]time.Time{}}, monitor.Sample{At: time.Now().UnixMilli(), MemoryUsed: &metric, TransmitBPS: &rate}}
	dir := t.TempDir()
	manager, err := NewManager(dir, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	config := scenario.Defaults()
	config.Channels = 1
	config.Token = "test-private-token"
	config.AP = "127.0.0.1"
	config.APCert = "ap.test.local"
	config.ReportNodeID = "A"
	settings := Settings{Config: config, Hosts: scenario.DefaultHosts()}
	for i, addr := range []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"} {
		settings.Hosts[i].Address = addr
	}
	if err = manager.Update(settings); err != nil {
		t.Fatal(err)
	}
	bad := config
	bad.ReportNodeIDs = []string{"A", "B"}
	if _, err = manager.Create(bad); err == nil {
		t.Fatal("accepted offline report target")
	}
	files, err := os.ReadDir(filepath.Join(dir, "reports"))
	if err != nil || len(files) != 0 {
		t.Fatalf("failed selection left report files: %v %v", files, err)
	}
	if got := config.Normalized().ReportNodeIDs; len(got) != 1 || got[0] != "A" {
		t.Fatal("legacy target lost")
	}
	config.ReportNodeIDs = []string{"A", "E", "A"}
	task, err := manager.Create(config)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { v, _ := manager.Get(task.ID); return v.State == "running" })
	// Simulate a real worker's cumulative report delivered before shutdown.
	manager.mu.Lock()
	run := manager.tasks[task.ID]
	manager.mu.Unlock()
	proc := task.Plan.Hosts[0].Processes[0]
	manager.event(run, worker.Event{Type: "report_quality", Host: task.Plan.Hosts[0].Host, Process: proc.ID, At: time.Now(), Quality: &worker.QualityTotals{Delay: map[int]int64{437: 1}, Final: true}})
	if err = manager.Stop(task.ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = manager.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewManager(dir, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	handler := (&HTTP{Manager: restarted}).Handler()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/reports", nil))
	var records []reportHeader
	if json.Unmarshal(w.Body.Bytes(), &records) != nil || len(records) != 2 || records[0].ID != task.ID {
		t.Fatalf("report list: %s", w.Body)
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/reports/"+task.ID, nil))
	var report struct {
		Quality *audioReport `json:"quality"`
		reportHeader
		Samples []reportSample
	}
	if err = json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Quality == nil || report.Quality.DelayP95 == nil || *report.Quality.DelayP95 != 437 {
		t.Fatalf("missing archived quality: %+v", report.Quality)
	}
	if w.Code != 200 || report.Host != "A" || report.State != "stopped" || report.IP != "127.0.0.1" || len(report.Samples) < 2 || report.End == nil || strings.Contains(w.Body.String(), config.Token) {
		t.Fatalf("invalid archived report: %s", w.Body)
	}
	row := report.Samples[len(report.Samples)-1]
	if row.Memory == nil || *row.Memory != 1 || row.TX == nil || *row.TX != 3.5 || row.RX != nil || row.Users != task.Plan.TotalConnections || row.Channels != 1 {
		t.Fatalf("incorrect aligned sample %+v", row)
	}
	other, err := restarted.readReportSamples(records[1].ID, false)
	if err != nil || records[1].Host != "E" || len(other) != len(report.Samples) {
		t.Fatal("missing second report", err)
	}
	for i, point := range other {
		a := report.Samples[i]
		if !point.Time.Equal(a.Time) || point.Users != a.Users || point.Channels != a.Channels || point.TX != nil || point.RX == nil || *point.RX != 3.5 {
			t.Fatalf("incorrect second target sample %+v", point)
		}
	}
}
func TestReportMembershipAndStaleTelemetry(t *testing.T) {
	at := time.Now().UTC()
	cpu := 75.0
	m := Manager{transport: &reportTestTransport{sample: monitor.Sample{At: at.Add(-2 * reportInterval).UnixMilli(), CPU: &cpu}}}
	file, err := os.CreateTemp(t.TempDir(), "samples")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	r := runState{report: &taskReports{targets: []*reportRecorder{{file: file, header: reportHeader{Host: "A"}}}}, connected: map[string]bool{"a/123/1": true, "b/123/1": true, "c/124/1": true, "d/125/10": false}}
	m.appendReportPoints(&r, at)
	if _, err = file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	var p reportSample
	if err = json.NewDecoder(file).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.CPU != nil || p.Channels != 2 || p.Users != 2 {
		t.Fatalf("unexpected sample %+v", p)
	}
}
