// Package meeting exposes the meeting queue through the console API. Worker
// scheduling and storage have an independent lifecycle from RTC tasks.
package meeting

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type Module struct {
	Origin string
	Client *http.Client
	Local  http.Handler
}

// NewLocal reuses the meeting HTTP module inside the center process.
func NewLocal(handler http.Handler) *Module {
	return &Module{Origin: "http://meeting.internal", Local: handler}
}

func New() *Module {
	origin := strings.TrimRight(os.Getenv("MEETING_WORKER_URL"), "/")
	if origin == "" {
		origin = "http://127.0.0.1:8812"
	}
	return &Module{Origin: origin, Client: &http.Client{
		Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (m *Module) Register(mux *http.ServeMux) {
	if m.Local != nil {
		// Retain the task notification protocol on the center's single listener.
		mux.HandleFunc("POST /api/events", func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
			if err != nil {
				failure(w, 413, "通知内容过大")
				return
			}
			m.send(w, r, "/api/events", "", "", bytes.NewReader(body))
		})
	}
	mux.HandleFunc("GET /api/meeting/config", func(w http.ResponseWriter, r *http.Request) { m.send(w, r, "/api/config", "", "", nil) })
	mux.HandleFunc("PUT /api/meeting/config", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
		if err != nil {
			failure(w, 413, "设置内容过大")
			return
		}
		m.send(w, r, "/api/config", "", "", bytes.NewReader(b))
	})
	mux.HandleFunc("GET /api/meeting/jobs", func(w http.ResponseWriter, r *http.Request) {
		m.send(w, r, "/api/jobs", "", "", nil)
	})
	mux.HandleFunc("GET /api/meeting/jobs/{id}/roster", func(w http.ResponseWriter, r *http.Request) { m.job(w, r, "roster", "") })
	mux.HandleFunc("GET /api/meeting/jobs/{id}/requests", func(w http.ResponseWriter, r *http.Request) {
		suffix := "requests"
		if q := r.URL.Query().Encode(); q != "" {
			suffix += "?" + q
		}
		m.job(w, r, suffix, "")
	})
	mux.HandleFunc("GET /api/meeting/jobs/{id}/failures", func(w http.ResponseWriter, r *http.Request) {
		m.job(w, r, "failures", "")
	})
	for _, action := range []string{"clean", "end-simulation", "leave"} {
		mux.HandleFunc("POST /api/meeting/jobs/{id}/"+action, func(w http.ResponseWriter, r *http.Request) { m.job(w, r, action, action) })
	}
	mux.HandleFunc("POST /api/meeting/jobs/{id}/retest", func(w http.ResponseWriter, r *http.Request) {
		m.job(w, r, "retest", "retest")
	})
	mux.HandleFunc("POST /api/meeting/jobs/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		m.job(w, r, "start", "start")
	})
	mux.HandleFunc("POST /api/meeting/simulations", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Scale string `json:"scale"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil || (input.Scale != "1x2" && input.Scale != "200x5") {
			failure(w, 400, "模拟规模只支持 1×2 或 200×5")
			return
		}
		m.send(w, r, "/api/events", "simulate", input.Scale, nil)
	})
	mux.HandleFunc("POST /api/meeting/events", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
		if err != nil {
			failure(w, 413, "通知内容过大")
			return
		}
		m.send(w, r, "/api/events", "", "", bytes.NewReader(b))
	})
}

func (m *Module) job(w http.ResponseWriter, r *http.Request, suffix, action string) {
	id := r.PathValue("id")
	if len(id) == 0 || len(id) > 100 {
		failure(w, 400, "无效任务 ID")
		return
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			failure(w, 400, "无效任务 ID")
			return
		}
	}
	m.send(w, r, "/api/jobs/"+id+"/"+suffix, action, "", nil)
}

func failure(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (m *Module) send(w http.ResponseWriter, r *http.Request, path, action, scale string, body io.Reader) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, m.Origin+path, body)
	if err != nil {
		failure(w, 503, "会议执行服务配置无效")
		return
	}
	req.Header.Set("Authorization", r.Header.Get("Authorization"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Meeting-Action", action)
	req.Header.Set("X-Meeting-Scenario", scale)
	if m.Local != nil {
		req.RemoteAddr = r.RemoteAddr
		m.Local.ServeHTTP(w, req)
		return
	}
	req.Header.Set("X-Meeting-Proxy", "1")
	resp, err := m.Client.Do(req)
	if err != nil {
		failure(w, 503, "会议执行服务暂时不可用")
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
