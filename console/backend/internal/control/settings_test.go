package control

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"rtcstress/internal/agent"
	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
)

func TestSaveSynchronizesOnlineAndNewNodesAndReconnects(t *testing.T) {
	hub := NewHub([]string{"B", "C", "D", "E"}, time.Second)
	defer hub.Close()
	server := httptest.NewServer(hub)
	defer server.Close()
	transport := &ClusterTransport{Hub: hub}
	m, err := NewManager(t.TempDir(), transport)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	var starts atomic.Int32
	startAgent := func(node string) string {
		directory := t.TempDir()
		done := make(chan error, 1)
		go func() {
			done <- agent.Run(ctx, agent.Options{Node: node, Center: url, WorkDir: directory, Start: func(context.Context, worker.Request, func(worker.Event)) (wire.TaskSession, error) {
				starts.Add(1)
				return nil, nil
			}})
		}()
		t.Cleanup(func() {
			cancel()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("agent did not exit")
			}
		})
		eventually(t, func() bool { return hub.Ready(node) })
		return filepath.Join(directory, "console-runs", ".node-"+node, "settings.json")
	}
	bPath := startAgent("B")
	s := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	s.Config.AP, s.Config.APCert, s.Config.Token = "127.0.0.10", "ap.test.local", "test-app"
	s.Config.SDKLogUploadServer = &scenario.SDKLogUploadServerInfo{ServerDomain: "logs.example.test", ServerPath: "/rtc/upload", ServerPort: 8443, ServerHTTPS: true}
	s.Hosts = append(s.Hosts, scenario.Host{ID: "D", Address: "127.0.0.4", WorkDir: "/home/bbt"}, scenario.Host{ID: "E", Address: "127.0.0.5", WorkDir: "/home/bbt"})
	s.Hosts[1].Name = "接收节点 B"
	for i := range s.Hosts {
		s.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3", "127.0.0.4", "127.0.0.5"}[i]
	}
	report, err := m.Save(ctx, s)
	if err != nil || len(report.Failed) != 0 || strings.Join(report.Applied, ",") != "A,B" {
		t.Fatalf("online node delivery failed: %+v %v", report, err)
	}
	checkFile := func(path, version string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var snapshot wire.SettingsSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != version || snapshot.Config.AP != s.Config.AP || snapshot.Config.DurationSec != s.Config.DurationSec || !reflect.DeepEqual(snapshot.Config.SDKLogUploadServer, s.Config.SDKLogUploadServer) {
			t.Fatal("node did not persist the complete saved snapshot", err)
		}
		if snapshot.Hosts[1].Name != "接收节点 B" {
			t.Fatal("node configuration synchronization lost the display name")
		}
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0600 {
			t.Fatal("settings file permissions are not private")
		}
	}
	checkFile(bPath, report.Version)
	cPath := startAgent("C")
	eventually(t, func() bool {
		for _, node := range hub.Nodes() {
			if node.ID == "C" {
				return node.ConfigVersion == report.Version
			}
		}
		return false
	})
	checkFile(cPath, report.Version)
	dPath, ePath := startAgent("D"), startAgent("E")
	for _, nodeID := range []string{"D", "E"} {
		eventually(t, func() bool {
			for _, node := range hub.Nodes() {
				if node.ID == nodeID {
					return node.ConfigVersion == report.Version
				}
			}
			return false
		})
	}
	checkFile(dPath, report.Version)
	checkFile(ePath, report.Version)
	firstVersion := report.Version
	s.Config.SDKLogUploadServer = &scenario.SDKLogUploadServerInfo{ServerDomain: "logs2.example.test", ServerPath: "/upload", ServerPort: 8080, ServerHTTPS: false}
	report, err = m.Save(ctx, s)
	if err != nil || len(report.Failed) != 0 || strings.Join(report.Applied, ",") != "A,B,C,D,E" || report.Version == firstVersion {
		t.Fatalf("updated snapshot did not synchronize: %+v %v", report, err)
	}
	checkFile(bPath, report.Version)
	checkFile(cPath, report.Version)
	checkFile(dPath, report.Version)
	checkFile(ePath, report.Version)
	if err := transport.Disconnect("B"); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		for _, node := range hub.Nodes() {
			if node.ID == "B" {
				return node.Online && node.Reconnects > 0 && node.ConfigVersion == report.Version
			}
		}
		return false
	})
	checkFile(bPath, report.Version)
	restored, err := NewManager(m.dataDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	restoredSettings, _ := restored.Settings()
	if !reflect.DeepEqual(restoredSettings.Config.SDKLogUploadServer, s.Config.SDKLogUploadServer) {
		t.Fatal("center restart lost the saved log upload address")
	}
	s.Config.SDKLogUploadServer = nil
	cleared, err := m.Save(ctx, s)
	if err != nil || len(cleared.Failed) > 0 || cleared.Version == report.Version {
		t.Fatal("clearing log upload address did not synchronize", err)
	}
	for _, path := range []string{bPath, cPath, dPath, ePath} {
		checkFile(path, cleared.Version)
	}
	if starts.Load() != 0 {
		t.Fatal("saving configuration started a worker")
	}
	before, _ := os.ReadFile(bPath)
	s.Config.ChannelStart = 99999999
	if _, err := m.Save(ctx, s); err == nil {
		t.Fatal("invalid settings were saved")
	}
	after, _ := os.ReadFile(bPath)
	if string(before) != string(after) {
		t.Fatal("invalid settings changed the node cache")
	}
}

func TestSaveReportsUnacknowledgedNodeButKeepsSavedSettings(t *testing.T) {
	hub := NewHub([]string{"B", "C"}, time.Second)
	defer hub.Close()
	server := httptest.NewServer(hub)
	defer server.Close()
	m, err := NewManager(t.TempDir(), &ClusterTransport{Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"?node=B", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.WriteJSON(wire.Frame{Type: "hello", Node: "B", BootID: "unacknowledged", Version: wire.Version}); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return hub.Ready("B") })
	acknowledged, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"?node=C", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer acknowledged.Close()
	if err := acknowledged.WriteJSON(wire.Frame{Type: "hello", Node: "C", BootID: "acknowledged", Version: wire.Version}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			var frame wire.Frame
			if acknowledged.ReadJSON(&frame) != nil {
				return
			}
			if frame.Type == "settings" && frame.Settings != nil {
				if acknowledged.WriteJSON(wire.Frame{Type: "result", RequestID: frame.RequestID, ConfigVersion: frame.Settings.Version}) != nil {
					return
				}
			}
		}
	}()
	eventually(t, func() bool { return hub.Ready("C") })
	s := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	for i := range s.Hosts {
		s.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	s.Config.Name = "saved despite missing acknowledgement"
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	report, err := m.Save(ctx, s)
	if err != nil || report.Failed["B"] == "" || len(report.Failed) != 1 || strings.Join(report.Applied, ",") != "A,C" {
		t.Fatalf("missing acknowledgement was not reported: %+v %v", report, err)
	}
	saved, _ := m.Settings()
	if saved.Config.Name != s.Config.Name {
		t.Fatal("successful persistence was rolled back on delivery timeout")
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if len(hub.pending) != 0 {
		t.Fatal("settings delivery left a pending RPC")
	}
}
