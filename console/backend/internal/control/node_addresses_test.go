package control

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rtcstress/internal/agent"
	"rtcstress/internal/scenario"
)

func TestNodeAddressRegistrationAndFallback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "node-addresses.json")
	hub, err := OpenHub(path, time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	manager, err := NewManager(dir, &ClusterTransport{Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	initial := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	for i, address := range []string{"10.20.0.10", "10.20.0.11", "10.20.0.13"} {
		initial.Hosts[i].Address = address
	}
	if err := manager.Update(initial); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(hub)
	defer server.Close()
	register := func(id, address string) {
		t.Helper()
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- agent.Run(ctx, agent.Options{Node: id, Address: address, Center: "ws" + strings.TrimPrefix(server.URL, "http"), WorkDir: dir})
		}()
		eventually(t, func() bool { return hub.Ready(id) })
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		eventually(t, func() bool { return !hub.Ready(id) })
	}
	check := func(id, address string, configured bool) {
		t.Helper()
		for _, n := range manager.Nodes() {
			if n.ID == id {
				if n.Address != address || n.AddressConfigured != configured {
					t.Fatalf("node %s: address=%q configured=%t", id, n.Address, n.AddressConfigured)
				}
				s, _ := manager.Settings()
				for _, host := range s.Hosts {
					if host.ID == id && host.Address == address {
						return
					}
				}
			}
		}
		t.Fatalf("missing expected address %q for node %s", address, id)
	}

	check("A", "10.20.0.10", false)
	register("B", "")
	check("B", "10.20.0.11", false)
	register("B", "10.20.0.12")
	check("B", "10.20.0.12", true)
	initial.Hosts[1].Name = "管理节点 B"
	if err := manager.Update(initial); err != nil { // Stale address from an open form.
		t.Fatal(err)
	}
	register("B", "10.20.0.22")
	check("B", "10.20.0.22", true)
	restored, err := OpenHub(path, time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	nodes := restored.Nodes()
	if len(nodes) != 2 || nodes[1].Online || nodes[1].ID != "B" || !nodes[1].AddressConfigured || nodes[1].Address != "10.20.0.22" {
		t.Fatalf("incorrect offline node after restart: %+v", nodes)
	}
	register("B", "")
	check("B", "10.20.0.12", false)
	register("new-node", "")
	check("new-node", "127.0.0.1", false)
}

func TestLocalWorkerAddressInSettingsAndTasks(t *testing.T) {
	dir := t.TempDir()
	hub, err := OpenHub(filepath.Join(dir, "node-addresses.json"), time.Second, "10.20.0.10")
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	// Use the real node registry with simulated worker execution.
	type registry interface{ Nodes() []NodeState }
	transport := struct {
		Transport
		registry
	}{&distributedTransport{epochs: map[string]time.Time{}}, hub}
	manager, err := NewManager(dir, transport)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		manager.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := manager.Wait(ctx); err != nil {
			t.Error(err)
		}
	})
	settings := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	settings.Config.Channels = 1
	settings.Config.Token = "test-app"
	settings.Config.AP = "127.0.0.1"
	settings.Config.APCert = "ap.test.local"
	for i, address := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"} {
		settings.Hosts[i].Address = address
	}
	if err := manager.Update(settings); err != nil {
		t.Fatal(err)
	}
	node := manager.Nodes()[0]
	if node.ID != "A" || node.Mode != "local" || !node.AddressConfigured || node.Address != "10.20.0.10" {
		t.Fatalf("incorrect local node: %+v", node)
	}
	saved, _ := manager.Settings()
	if saved.Hosts[0].Address != node.Address {
		t.Fatal("settings did not use the local worker address")
	}
	task, err := manager.Create(saved.Config)
	if err != nil {
		t.Fatal(err)
	}
	for _, machine := range task.Machines {
		if machine.NodeID == "A" && machine.NodeAddress == node.Address {
			return
		}
	}
	t.Fatal("local worker address missing from task details")
}

func TestDeleteOfflineNodeAcrossRestartAndReconnect(t *testing.T) {
	dir := t.TempDir()
	open := func() (*Hub, *Manager) {
		t.Helper()
		hub, err := OpenHub(filepath.Join(dir, "node-addresses.json"), time.Second, "")
		if err != nil {
			t.Fatal(err)
		}
		manager, err := NewManager(dir, &ClusterTransport{Hub: hub})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(hub.Close)
		return hub, manager
	}
	hub, manager := open()
	extra := scenario.Host{ID: "retired", Address: "10.0.0.44", WorkDir: "/tmp/worker"}
	settings, _ := manager.Settings()
	// This scenario explicitly assigns B so deletion is blocked until it is unassigned.
	settings.Config = scenario.Defaults()
	settings.Hosts = scenario.DefaultHosts()
	for i := range settings.Hosts {
		settings.Hosts[i].Address = "localhost"
	}
	settings.Hosts = append(settings.Hosts, extra)
	if err := manager.Update(settings); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer((&HTTP{Hub: hub, Manager: manager}).Handler())
	defer server.Close()
	connect := func() func() {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		workDir := t.TempDir()
		go func() {
			done <- agent.Run(ctx, agent.Options{Node: extra.ID, Address: extra.Address, Center: "ws" + strings.TrimPrefix(server.URL, "http") + "/ws/agent", WorkDir: workDir})
		}()
		eventually(t, func() bool { return hub.Ready(extra.ID) })
		return func() {
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			eventually(t, func() bool { return !hub.Ready(extra.ID) })
		}
	}
	remove := func(id string, want int) {
		t.Helper()
		req, err := http.NewRequest(http.MethodDelete, server.URL+"/api/nodes/"+id, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("delete %s: got %d, want %d", id, resp.StatusCode, want)
		}
	}
	stop := connect()
	remove(extra.ID, http.StatusConflict)
	stop()
	remove("A", http.StatusConflict)
	remove("B", http.StatusConflict) // The saved scene still assigns work to B.
	remove(extra.ID, http.StatusOK)
	remove(extra.ID, http.StatusNotFound)
	_, restored := open()
	for _, m := range []*Manager{manager, restored} {
		s, _ := m.Settings()
		if slices.ContainsFunc(s.Hosts, func(host scenario.Host) bool { return host.ID == extra.ID }) ||
			slices.ContainsFunc(m.Nodes(), func(n NodeState) bool { return n.ID == extra.ID }) {
			t.Fatal("deleted node remains registered")
		}
	}
	stop = connect()
	stop()
}
