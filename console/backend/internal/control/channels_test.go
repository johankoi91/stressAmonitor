package control

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"rtcstress/internal/scenario"
)

func TestSavedPrefixedChannelsMigrateOnce(t *testing.T) {
	for _, start := range []int{1000, 200000000, 999999999} {
		dir := t.TempDir()
		s := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
		s.Config.ChannelPrefix = "lixun"
		s.Config.ChannelStart = start
		s.Config.Name = "preserve user settings"
		s.Config.Token = "test-credential"
		path := filepath.Join(dir, "settings.json")
		if err := writeJSON(path, s); err != nil {
			t.Fatal(err)
		}
		m, err := NewManager(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		want := s
		want.Config.ChannelPrefix = ""
		switch start {
		case 1000:
			want.Config.ChannelStart = 100001000
		case 999999999:
			want.Config.ChannelStart = scenario.MinChannelNumber
		}
		if !reflect.DeepEqual(m.settings, want) {
			t.Fatal("migration changed unrelated settings or chose an invalid channel range")
		}
		first, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved Settings
		if err := json.Unmarshal(first, &saved); err != nil || !reflect.DeepEqual(saved, want) {
			t.Fatal("numeric channel configuration was not persisted", err)
		}
		if _, err := NewManager(dir, nil); err != nil {
			t.Fatal(err)
		}
		second, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(first, second) {
			t.Fatal("migration repeated after restart", err)
		}
	}
}

func TestAPIRejectsInvalidChannelConfiguration(t *testing.T) {
	m, err := NewManager(t.TempDir(), inertTransport{})
	if err != nil {
		t.Fatal(err)
	}
	valid := Settings{Config: scenario.Defaults(), Hosts: scenario.DefaultHosts()}
	valid.Config.Token, valid.Config.AP, valid.Config.APCert = "test-app", "127.0.0.1", "test.local"
	for i := range valid.Hosts {
		valid.Hosts[i].Address = []string{"127.0.0.1", "127.0.0.2", "127.0.0.3"}[i]
	}
	if err := m.Update(valid); err != nil {
		t.Fatal(err)
	}
	h := (&HTTP{Manager: m}).Handler()
	for _, change := range []func(*scenario.Config){
		func(c *scenario.Config) { c.ChannelStart = 99999999 },
		func(c *scenario.Config) { c.ChannelStart = 1000000000 },
		func(c *scenario.Config) { c.ChannelStart = 999999801 },
		func(c *scenario.Config) { c.ChannelPrefix = "lixun" },
	} {
		c := valid.Config
		change(&c)
		for _, path := range []string{"/api/settings", "/api/plan", "/api/tasks"} {
			var body any = c
			method := "POST"
			if path == "/api/settings" {
				method = "PUT"
				body = Settings{Config: c, Hosts: valid.Hosts}
			}
			data, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, httptest.NewRequest(method, path, bytes.NewReader(data)))
			if response.Code != 400 {
				t.Fatalf("%s accepted invalid channel configuration: %d", path, response.Code)
			}
		}
	}
}
