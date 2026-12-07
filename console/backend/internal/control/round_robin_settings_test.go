package control

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"rtcstress/internal/agent"
	"rtcstress/internal/scenario"
	"strings"
	"testing"
	"time"
)

func TestRoundRobinAndPreviousModeSaveToAgent(t *testing.T) {
	hub := NewHub([]string{"B"}, time.Second)
	defer hub.Close()
	manager, err := NewManager(t.TempDir(), &ClusterTransport{Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(hub)
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	directory := t.TempDir()
	done := make(chan error, 1)
	go func() {
		done <- agent.Run(ctx, agent.Options{Node: "B", Center: "ws" + strings.TrimPrefix(server.URL, "http") + "/ws/agent", WorkDir: directory})
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("agent did not exit")
		}
	}()
	eventually(t, func() bool { return hub.Ready("B") })
	c := scenario.Defaults()
	c.AllocationPolicy = "indexed"
	c.Channels = 2
	c.UsersPerChannel = 3
	c.TotalUIDs = 6
	c.Allocations = []scenario.RoleAllocation{
		{Role: "A", NodeID: "A", ChannelCount: 2, ChannelIndexes: "0-1", UIDBase: 100000, PublishersPerChannel: intPointer(1), ReceiversPerChannel: intPointer(1), ProcessCount: 1, MaxUIDsPerProcess: 4},
		{Role: "B", NodeID: "B", ChannelCount: 2, ChannelIndexes: "0-1", UIDBase: 200000, PublishersPerChannel: intPointer(1), ReceiversPerChannel: intPointer(0), ProcessCount: 1, MaxUIDsPerProcess: 2},
	}
	hosts := scenario.DefaultHosts()
	for i := range hosts {
		hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	for _, mode := range []string{"round_robin", "staggered"} {
		c.Schedule.Mode = mode
		result, err := manager.Save(ctx, Settings{Config: c, Hosts: hosts})
		if err != nil || len(result.Failed) > 0 {
			t.Fatal("mode save failed", result, err)
		}
		data, err := os.ReadFile(filepath.Join(directory, "console-runs", ".node-B", "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		var saved struct {
			Config scenario.Config `json:"config"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if saved.Config.Schedule.Mode != mode || saved.Config.Schedule.WindowMS != 5000 || saved.Config.Schedule.GapMS != 500 {
			t.Fatal("agent did not persist selected mode")
		}
	}
}
