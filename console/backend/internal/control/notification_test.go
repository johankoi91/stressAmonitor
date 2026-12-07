package control

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	meetingworker "rtcstress/internal/meeting/worker"
	"rtcstress/internal/scenario"
)

func TestReadyTaskPushesRosterAndTerminationClosesAdmission(t *testing.T) {
	client, err := meetingworker.NewClient("http://localhost", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	inbox := meetingworker.NewService(client).Handler("", "secret")
	seen := make(chan string, 8)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/events" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("unexpected notification")
			return
		}
		result := httptest.NewRecorder()
		inbox.ServeHTTP(result, r)
		if result.Code/100 != 2 {
			t.Errorf("receiver HTTP %d: %s", result.Code, result.Body.String())
		}
		t.Log(result.Body.String())
		seen <- result.Body.String()
		w.WriteHeader(result.Code)
		w.Write(result.Body.Bytes())
	}))
	defer receiver.Close()
	m, err := NewManager(t.TempDir(), &distributedTransport{epochs: map[string]time.Time{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err = m.ConfigureNotifications(ctx, receiver.URL, "", "secret"); err != nil {
		t.Fatal(err)
	}
	c := scenario.Defaults()
	c.Channels = 1
	c.DurationSec = 1
	c.Schedule.OffsetMS = 0
	c.Token, c.AP, c.APCert = "test-app", "127.0.0.1", "test.invalid"
	s := Settings{Config: c, Hosts: scenario.DefaultHosts()}
	for i := range s.Hosts {
		s.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	if err = m.Update(s); err != nil {
		t.Fatal(err)
	}
	stopped, err := m.Create(c)
	if err != nil {
		t.Fatal(err)
	}
	m.Stop(stopped.ID)
	if err = m.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	c.ChannelStart = 612333798
	task, err := m.Create(c)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-ctx.Done():
		t.Fatal("missing notification")
	}
	w := httptest.NewRecorder()
	inbox.ServeHTTP(w, httptest.NewRequest("GET", "/api/jobs/"+task.ID+"/roster", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "612333798") {
		t.Fatal(w.Body.String())
	}
	w = httptest.NewRecorder()
	inbox.ServeHTTP(w, httptest.NewRequest("GET", "/api/jobs/"+stopped.ID+"/roster", nil))
	if w.Code != 404 {
		t.Fatal("stopped run sent a notification")
	}
	// The primary task must be joinable while RTC is still running.
	w = httptest.NewRecorder()
	inbox.ServeHTTP(w, httptest.NewRequest("GET", "/api/jobs", nil))
	if !strings.Contains(w.Body.String(), `"state":"pending"`) {
		t.Fatal(w.Body.String())
	}
	select {
	case <-seen:
	case <-ctx.Done():
		t.Fatal("timed completion did not notify")
	}
	w = httptest.NewRecorder()
	inbox.ServeHTTP(w, httptest.NewRequest("GET", "/api/jobs", nil))
	if !strings.Contains(w.Body.String(), `"state":"cleanable"`) {
		t.Fatal(w.Body.String())
	}
	if err = m.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	manual, err := m.Create(c)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-ctx.Done():
		t.Fatal("missing second ready notice")
	}
	if err = m.Stop(manual.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-seen:
	case <-ctx.Done():
		t.Fatal("manual stop did not notify")
	}
	w = httptest.NewRecorder()
	inbox.ServeHTTP(w, httptest.NewRequest("GET", "/api/jobs", nil))
	if strings.Count(w.Body.String(), `"state":"cleanable"`) != 2 {
		t.Fatal(w.Body.String())
	}
	off := ""
	c.NotifyAddress = &off
	if err = m.notificationConfig(&c); err != nil || *c.NotifyAddress != "" {
		t.Fatal("explicitly disabled address not respected")
	}
	foreign := "unknown.invalid:8812"
	c.NotifyAddress = &foreign
	if m.notificationConfig(&c) == nil {
		t.Fatal("unexpected destination accepted")
	}
}
