package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestDetailsDiagnoseAndRedact(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			fmt.Fprint(w, `{"code":0,"data":{"token":"opaque-sample-value"}}`)
			return
		}
		w.Header().Set("x-trace-id", "trace-501")
		w.WriteHeader(403)
		fmt.Fprint(w, `{"code":13,"msg":"member rejected: opaque-sample-value","data":{"nested":[{"userToken":"another-private-value"}]}}`)
	}))
	defer api.Close()
	c, _ := NewClient(api.URL, "app", 0)
	s := NewService(c)
	e, _ := Simulation(1, 2, "123456789")
	s.receive(e)
	cj := &activeJob{id: e.TaskID, attempt: 1}
	m := s.tasks[e.TaskID].members[0]
	_, err := c.Join(withRecorder(context.Background(), s, cj, m), m)
	if err == nil {
		t.Fatal("expected rejected entry")
	}
	handler := s.Handler("", "")
	for i := 1; i <= 2; i++ {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/api/jobs/%s/requests?seq=%d", e.TaskID, i), nil))
		var detail struct {
			Record   requestRecord
			Exchange exchangeDetail
		}
		if json.Unmarshal(w.Body.Bytes(), &detail) != nil {
			t.Fatal(w.Body.String())
		}
		if strings.Contains(w.Body.String(), "opaque-sample-value") || strings.Contains(w.Body.String(), "another-private-value") {
			t.Fatal("credential leaked")
		}
		if !strings.Contains(detail.Exchange.Response.Text, masked) {
			t.Fatal("redaction missing")
		}
		if i == 2 && (detail.Record.Status != 403 || detail.Record.Trace != "trace-501" || !strings.Contains(detail.Exchange.Request.Text, "streamUuid") || !strings.Contains(detail.Exchange.Error, "member rejected")) {
			t.Fatal("diagnostics incomplete", detail)
		}
	}
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest("GET", "/api/jobs/"+e.TaskID+"/requests", nil))
	if strings.Contains(page.Body.String(), "streamUuid") {
		t.Fatal("list returned a body")
	}
}

func TestTimeoutSnapshot(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer api.Close()
	c, _ := NewClient(api.URL, "app", 0)
	c.http.Timeout = 40 * time.Millisecond
	s := NewService(c)
	e, _ := Simulation(1, 2, "123456789")
	s.receive(e)
	m := s.tasks[e.TaskID].members[0]
	_, err := c.Join(withRecorder(context.Background(), s, &activeJob{id: e.TaskID, attempt: 1}, m), m)
	row := s.tasks[e.TaskID].history[0]
	if err == nil || row.Status != 0 || row.exchange.Response.Bytes != 0 || row.exchange.Error == "" || row.Detail != "连接或响应超时" {
		t.Fatal(row, err)
	}
}
