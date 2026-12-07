package control

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"rtcstress/internal/scenario"
)

type namedNodeTransport struct{ inertTransport }

func (namedNodeTransport) Nodes() []NodeState {
	return []NodeState{{ID: "A", Online: true}, {ID: "B", Online: true}, {ID: "C", Online: true}}
}

func TestNodeNamesPersistAndDoNotChangeTaskIdentity(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir, namedNodeTransport{})
	if err != nil {
		t.Fatal(err)
	}
	s := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	for i := range s.Hosts {
		s.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	plan, err := scenario.Build(s.Config)
	if err != nil {
		t.Fatal(err)
	}
	s.Hosts[1].Name = "  宁波压测机  "
	if _, err := m.Save(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	saved, _ := m.Settings()
	if saved.Hosts[1].Name != "宁波压测机" || saved.Hosts[1].ID != "B" {
		t.Fatal("display name was not normalized or changed node identity")
	}
	if nodes := m.Nodes(); nodes[1].Name != "宁波压测机" || nodes[1].ID != "B" {
		t.Fatal("node API did not expose the configured name")
	}
	m, err = NewManager(dir, namedNodeTransport{})
	if err != nil {
		t.Fatal(err)
	}
	saved, _ = m.Settings()
	if saved.Hosts[1].Name != "宁波压测机" {
		t.Fatal("restart lost the saved node name")
	}
	after, err := scenario.Build(saved.Config)
	if err != nil || !reflect.DeepEqual(plan, after) {
		t.Fatal("renaming changed the RTC channel/UID plan", err)
	}
	saved.Hosts[1].Name = ""
	if _, err := m.Save(context.Background(), saved); err != nil {
		t.Fatal("clearing a display name failed", err)
	}
}

func TestNodeNameAPIRejectsInvalidNames(t *testing.T) {
	m, err := NewManager(t.TempDir(), inertTransport{})
	if err != nil {
		t.Fatal(err)
	}
	s := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	for i := range s.Hosts {
		s.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	h := (&HTTP{Manager: m}).Handler()
	for _, name := range []string{strings.Repeat("压", 41), "节点\n名称", "节点\x00名称"} {
		s.Hosts[1].Name = name
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/settings", bytes.NewReader(data)))
		if w.Code != 400 {
			t.Fatalf("invalid node name was accepted: status %d", w.Code)
		}
	}
	s.Hosts[1].Name = strings.Repeat("压", 40)
	if _, err := m.Save(context.Background(), s); err != nil {
		t.Fatal("valid Unicode name was rejected", err)
	}
}
