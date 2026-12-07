package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"rtcstress/internal/monitor"
	"rtcstress/internal/wire"
)

func TestIdleNodeReportsServiceCPUToResourceMonitor(t *testing.T) {
	hub := NewHub(nil, time.Second)
	defer hub.Close()
	manager, err := NewManager(t.TempDir(), inertTransport{})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	server := httptest.NewServer((&HTTP{Hub: hub, Manager: manager}).Handler())
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws/agent?node=B", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(wire.Frame{Type: "hello", Node: "B", BootID: "test-boot"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	first := now - monitor.ProcessInterval.Milliseconds()
	for _, at := range []int64{first, now} {
		cpu := 37.5
		if at == first {
			cpu = 18
		}
		snap := monitor.ProcessSnapshot{At: at, Boot: "host-boot", Rows: []monitor.ProcessCPU{
			{PID: 35, Start: 100, Name: "postgres", CPU: &cpu},
			{PID: 80, Start: 205, Name: "nginx", CPU: &cpu},
		}}
		if err := conn.WriteJSON(wire.Frame{Type: "process_cpu", Processes: &snap}); err != nil {
			t.Fatal(err)
		}
	}
	query := func(search, until string) monitor.ProcessPage {
		t.Helper()
		resp, err := server.Client().Get(server.URL + "/api/telemetry/processes/B?minutes=15&search=" + search + "&until=" + until)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var page monitor.ProcessPage
		if resp.StatusCode != http.StatusOK {
			t.Fatal(resp.Status)
		}
		if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	eventually(t, func() bool {
		p := query("postgres", "")
		return p.Total == 1 && len(p.Times) == 2 && p.Rows[0].PID == 35 && p.Rows[0].Values[1] != nil && *p.Rows[0].Values[1] == 37.5
	})
	p := query("80", strconv.FormatInt(first, 10))
	if len(p.Rows) != 1 || p.Rows[0].Name != "nginx" || len(p.Times) != 1 || p.Times[0] != first || p.Rows[0].Values[0] == nil || *p.Rows[0].Values[0] != 18 {
		t.Fatalf("frozen PID search returned %+v", p)
	}
}
