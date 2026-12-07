package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBundledMeetingDefaultsSeedAndSavedSettingsWin(t *testing.T) {
	c, _ := NewClient(DefaultHost, DefaultApp, 0)
	s := NewService(c)
	dir := t.TempDir()
	preset, file := filepath.Join(dir, "preset.json"), filepath.Join(dir, "meeting", "settings.json")
	cfg := s.settings
	cfg.Host, cfg.MemberRate, cfg.TimeoutSec = "http://meeting.example:18080", 7, 17
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(preset, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureDefaults(file, preset); err != nil || s.settings != cfg {
		t.Fatal("preset did not initialize new deployment", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("initial settings were not persisted", err)
	}
	cfg.MemberRate = 9
	if err := s.apply(cfg, true); err != nil {
		t.Fatal(err)
	}
	restored := NewService(c)
	if err := restored.ConfigureDefaults(file, preset); err != nil || restored.settings != cfg {
		t.Fatal("restart replaced saved settings", err)
	}
}

func TestEnvironmentSnapshotAndSettingsRestart(t *testing.T) {
	server := func(hits *atomic.Int32, app string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			switch {
			case strings.HasSuffix(r.URL.Path, "/token"):
				fmt.Fprint(w, `{"code":0,"data":{"token":"test"}}`)
			case strings.HasSuffix(r.URL.Path, "/entry"):
				if !strings.Contains(r.URL.Path, "/apps/"+app+"/") {
					t.Errorf("wrong app on %s", r.URL.Path)
				}
				var input struct{ StreamUUID string }
				json.NewDecoder(r.Body).Decode(&input)
				fmt.Fprintf(w, `{"code":0,"data":{"localUser":{"userUuid":%q,"streamUuid":%q},"room":{"roomInfo":{"roomUuid":"internal"}}}}`, r.Header.Get("X-Agora-Uid"), input.StreamUUID)
			default:
				fmt.Fprint(w, `{"code":0}`)
			}
		}))
	}
	var first, second atomic.Int32
	nextApp := strings.Repeat("a", 32)
	one, two := server(&first, DefaultApp), server(&second, nextApp)
	defer one.Close()
	defer two.Close()
	c, _ := NewClient(one.URL, DefaultApp, 0)
	s := NewService(c)
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := s.Configure(file, two.URL); err != nil {
		t.Fatal(err)
	}
	old, _ := Simulation(1, 2, "123456781")
	s.receive(old)
	cfg := s.settings
	cfg.Host = two.URL
	cfg.AppID = nextApp
	cfg.MemberRate = 20
	cfg.RequestRate = 100
	cfg.TimeoutSec = 7
	if err := s.apply(cfg, true); err != nil {
		t.Fatal(err)
	}
	later, _ := Simulation(1, 2, "123456782")
	s.receive(later)
	for _, e := range []event{old, later} {
		if err := s.start(e.TaskID); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
		s.mu.Lock()
		ready := s.tasks[old.TaskID].State == "done" && s.tasks[later.TaskID].State == "done"
		s.mu.Unlock()
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if first.Load() != 6 || second.Load() != 6 {
		t.Fatal("incorrect target", first.Load(), second.Load())
	}
	restored := NewService(c)
	if err := restored.Configure(file, two.URL); err != nil || restored.settings != cfg || len(restored.tasks) != 0 {
		t.Fatal("restart settings", err)
	}
	bad := cfg
	bad.RequestRate = 0
	if err := s.apply(bad, true); err == nil || s.settings != cfg {
		t.Fatal("invalid rate applied")
	}
	bad = cfg
	bad.Host = "http://unlisted.invalid/path"
	if err := s.apply(bad, true); err == nil {
		t.Fatal("non-root target applied")
	}
}

func TestPacerChangeWakesPendingRequests(t *testing.T) {
	var p requestPacer
	p.update(1)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := p.wait(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	done := make(chan error, 1)
	go func() { done <- p.wait(ctx) }()
	p.update(20)
	if err := <-done; err != nil || time.Since(start) < 45*time.Millisecond {
		t.Fatal("pending request was not paced at the updated rate", err)
	}
}
