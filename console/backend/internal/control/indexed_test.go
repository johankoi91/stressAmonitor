package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rtcstress/internal/scenario"
)

func TestIndexedStartsAllNodesBeforeAudio(t *testing.T) {
	transport := &distributedTransport{expected: 3, epochs: map[string]time.Time{}}
	m, err := NewManager(t.TempDir(), transport)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		m.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := m.Wait(ctx); err != nil {
			t.Error(err)
		}
	}()
	c := scenario.Defaults()
	c.AllocationPolicy, c.Channels, c.UsersPerChannel, c.TotalUIDs = "indexed", 2, 5, 10
	c.Token, c.AP, c.APCert = "test-app", "127.0.0.1", "ap.test.local"
	c.Allocations = []scenario.RoleAllocation{
		{Role: "A", NodeID: "A", ChannelCount: 2, ChannelIndexes: "0-1", UIDBase: 100000, PublishersPerChannel: intPointer(1), ReceiversPerChannel: intPointer(1), ProcessCount: 1, MaxUIDsPerProcess: 4},
		{Role: "B", NodeID: "B", ChannelCount: 2, ChannelIndexes: "0-1", UIDBase: 200000, PublishersPerChannel: intPointer(1), ReceiversPerChannel: intPointer(1), ProcessCount: 1, MaxUIDsPerProcess: 4},
		{Role: "C", NodeID: "C", ChannelCount: 2, ChannelIndexes: "0-1", UIDBase: 300000, PublishersPerChannel: intPointer(0), ReceiversPerChannel: intPointer(1), ProcessCount: 1, MaxUIDsPerProcess: 2},
	}
	s := Settings{Config: c, Hosts: scenario.DefaultHosts()}
	for i := range s.Hosts {
		s.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	if err := m.Update(s); err != nil {
		t.Fatal(err)
	}
	task, err := m.Create(c)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { current, _ := m.Get(task.ID); return current.State == "running" })
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if transport.premature || transport.started != 3 || len(transport.epochs) != 2 || transport.epochs["A"].IsZero() || !transport.epochs["A"].Equal(transport.epochs["B"]) {
		t.Fatal("indexed nodes did not join before synchronized publishing")
	}
}

func TestIndexedPreviewDraftAndReadOnlyManifest(t *testing.T) {
	m, err := NewManager(t.TempDir(), inertTransport{})
	if err != nil {
		t.Fatal(err)
	}
	s := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	s.Config.AllocationPolicy, s.Config.Channels, s.Config.UsersPerChannel, s.Config.TotalUIDs = "indexed", 2, 5, 10
	s.Config.Token, s.Config.AP, s.Config.APCert = "private-config-only", "127.0.0.99", "ap.test.local"
	s.Config.Allocations = []scenario.RoleAllocation{
		{Role: "A", NodeID: "A", ChannelCount: 2, ChannelIndexes: "0-1", UIDBase: 100000, PublishersPerChannel: intPointer(2), ReceiversPerChannel: intPointer(1), ProcessCount: 1, MaxUIDsPerProcess: 6},
		{Role: "B", NodeID: "B", ChannelCount: 2, ChannelIndexes: "0-1", UIDBase: 200000, PublishersPerChannel: intPointer(0), ReceiversPerChannel: intPointer(2), ProcessCount: 1, MaxUIDsPerProcess: 4},
	}
	for i := range s.Hosts {
		s.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	h := (&HTTP{Manager: m}).Handler()
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(data)))
		return w
	}
	partial := s.Config
	partial.Allocations = nil
	w := call("POST", "/api/scenario/preview", partial)
	var preview struct {
		Pool  scenario.ChannelPool `json:"pool"`
		Plan  *scenario.Plan       `json:"plan"`
		Error string               `json:"error"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || len(preview.Pool.Channels) != 2 || preview.Plan != nil || preview.Error == "" {
		t.Fatal("partial pool preview failed", w.Code, w.Body.String())
	}
	if m.CurrentID() != "" {
		t.Fatal("preview created a task")
	}
	w = call("POST", "/api/scenario/preview", s.Config)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || preview.Plan == nil || preview.Plan.TotalConnections != 10 || preview.Error != "" {
		t.Fatal("valid indexed preview failed", w.Code, w.Body.String())
	}
	if _, err := m.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	w = call("GET", "/api/scenario/manifest", nil)
	var manifest struct {
		Version      string `json:"scenarioVersion"`
		Count        int    `json:"participantCount"`
		Participants []struct {
			UID    uint64 `json:"uid"`
			Stream string `json:"streamUuid"`
			User   string `json:"userUuid"`
			Node   string `json:"nodeId"`
			Room   string `json:"roomNumber"`
		} `json:"participants"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &manifest) != nil || manifest.Count != 10 || len(manifest.Version) != 64 {
		t.Fatal("manifest export failed", w.Code)
	}
	identities, uidCounts := map[string]bool{}, map[uint64]int{}
	for _, p := range manifest.Participants {
		if p.UID == 0 || p.User != p.Stream || p.Stream == "" || p.Node == "" || len(p.Room) != 9 {
			t.Fatal("manifest identity missing")
		}
		key := scenario.Key(p.Room, p.UID)
		if identities[key] {
			t.Fatal("manifest repeated a UID within the same room")
		}
		identities[key] = true
		uidCounts[p.UID]++
	}
	if len(identities) != 10 || len(uidCounts) != 5 {
		t.Fatal("manifest dropped connections with a UID reused in another channel")
	}
	for _, count := range uidCounts {
		if count != 2 {
			t.Fatal("UID did not reset in each channel")
		}
	}
	if strings.Contains(w.Body.String(), s.Config.Token) || strings.Contains(w.Body.String(), s.Config.APCert) {
		t.Fatal("manifest exported private configuration")
	}
	if m.CurrentID() != "" {
		t.Fatal("manifest access started a task")
	}
	w2 := call("GET", "/api/scenario/manifest", nil)
	if w2.Body.String() != w.Body.String() {
		t.Fatal("manifest not deterministic")
	}
	old := scenario.Defaults()
	w = call("POST", "/api/scenario/indexed-draft", old)
	var draft scenario.Config
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &draft) != nil || !draft.Indexed() || len(draft.Allocations) != 3 || draft.Allocations[0].UIDBase != 0 {
		t.Fatal("legacy draft conversion failed", w.Code)
	}
	stored, _ := m.Settings()
	if stored.Config.TotalUIDs != 10 {
		t.Fatal("draft conversion overwrote saved settings")
	}
}

func intPointer(n int) *int { return &n }
