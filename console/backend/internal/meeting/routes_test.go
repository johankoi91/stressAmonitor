package meeting

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"rtcstress/internal/meeting/worker"
)

func TestEmbeddedMeetingRoutesAndNotificationAuthentication(t *testing.T) {
	c, err := worker.NewClient(worker.DefaultHost, worker.DefaultApp, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := worker.NewService(c)
	mux := http.NewServeMux()
	NewLocal(s.Handler("", "test-secret")).Register(mux)
	call := func(method, path string, body []byte, authorized bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if authorized {
			req.Header.Set("Authorization", "Bearer test-secret")
		}
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		return out
	}
	config := call("GET", "/api/meeting/config", nil, false)
	if config.Code != 200 {
		t.Fatal("embedded config unavailable", config.Code)
	}
	var cfg struct{ Settings worker.Settings }
	if err := json.Unmarshal(config.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.Host != "" {
		t.Fatal("new deployment has preset host")
	}
	cfg.Settings.Host = "https://meeting.example.test"
	cfg.Settings.MemberRate = 7
	body, _ := json.Marshal(cfg.Settings)
	if out := call("PUT", "/api/meeting/config", body, false); out.Code != 200 {
		t.Fatal("embedded settings update failed", out.Code)
	}
	event, err := worker.Simulation(1, 2, "123456789")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = json.Marshal(event)
	if out := call("POST", "/api/events", body, false); out.Code != 401 {
		t.Fatal("notification bypassed authentication", out.Code)
	}
	if out := call("POST", "/api/events", body, true); out.Code != 201 {
		t.Fatal("notification was not delivered locally", out.Code)
	}
	if out := call("POST", "/api/meeting/events", body, true); out.Code != 200 {
		t.Fatal("notification was not deduplicated", out.Code)
	}
	if out := call("GET", "/api/meeting/jobs", nil, false); out.Code != 200 {
		t.Fatal("embedded jobs unavailable", out.Code)
	}
}
