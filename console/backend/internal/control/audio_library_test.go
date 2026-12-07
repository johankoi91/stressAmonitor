package control

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"rtcstress/internal/agent"
	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAudioLibrarySyncsIdleNewAndReconnectedNodes(t *testing.T) {
	hub := NewHub([]string{"B", "C"}, time.Second)
	defer hub.Close()
	manager, err := NewManager(t.TempDir(), &ClusterTransport{Hub: hub})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer((&HTTP{Manager: manager, Hub: hub}).Handler())
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var starts atomic.Int32
	launch := func(id string) string {
		dir := t.TempDir()
		done := make(chan error, 1)
		go func() {
			done <- agent.Run(ctx, agent.Options{Node: id, Center: "ws" + strings.TrimPrefix(server.URL, "http") + "/ws/agent", WorkDir: dir, Start: func(context.Context, worker.Request, func(worker.Event)) (wire.TaskSession, error) {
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
		eventually(t, func() bool { return hub.Ready(id) })
		return dir
	}
	b := launch("B")
	fixture, err := os.ReadFile("../worker/testdata/silence-20ms.opus")
	if err != nil {
		t.Fatal(err)
	}
	uploaded := []AudioFile{}
	for _, name := range []string{"first.opus", "second.opus", "third.opus"} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("file", name)
		part.Write(fixture)
		form.Close()
		request := httptest.NewRequest("POST", "/api/audio", &body)
		request.Header.Set("Content-Type", form.FormDataContentType())
		response := httptest.NewRecorder()
		manager.audio.Upload(response, request)
		if response.Code != 201 {
			t.Fatal(response.Body.String())
		}
		var f AudioFile
		json.Unmarshal(response.Body.Bytes(), &f)
		uploaded = append(uploaded, f)
	}
	report := hub.SyncAudioLibrary(ctx, manager.audio.Assets())
	if len(report.Failed) > 0 {
		t.Fatal(report)
	}
	verify := func(dir string) {
		t.Helper()
		for _, f := range uploaded {
			data, err := os.ReadFile(filepath.Join(dir, "console-runs", "audio-cache", f.ID+f.Extension))
			if err != nil || !bytes.Equal(data, fixture) {
				t.Fatal("asset missing on idle node", err)
			}
		}
	}
	verify(b)
	c := launch("C")
	eventually(t, func() bool {
		for _, n := range hub.Nodes() {
			if n.ID == "C" {
				return n.AudioCount == 3 && n.AudioVersion == wire.AudioVersion(manager.audio.Assets())
			}
		}
		return false
	})
	verify(c)
	corrupted := filepath.Join(b, "console-runs", "audio-cache", uploaded[0].ID+uploaded[0].Extension)
	os.WriteFile(corrupted, []byte("corrupt"), 0600)
	if err := (&ClusterTransport{Hub: hub}).Disconnect("B"); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { data, _ := os.ReadFile(corrupted); return bytes.Equal(data, fixture) })
	verify(b)
	if starts.Load() != 0 || manager.CurrentID() != "" {
		t.Fatal("library synchronization launched a load task")
	}
	cfg := scenario.Defaults()
	cfg.AllocationPolicy = "indexed"
	cfg.AudioChannels = 1
	cfg.Allocations = []scenario.RoleAllocation{{Role: "A", NodeID: "A", PublishersPerChannel: intPointer(3), PublisherAudioFiles: []string{"asset:" + uploaded[0].ID, "asset:" + uploaded[1].ID, "asset:" + uploaded[2].ID}}}
	normalized, err := manager.audio.Normalize(cfg)
	if err != nil || normalized.AudioInputMode != "opus" || len(normalized.MaterialLabels) != 3 {
		t.Fatal("custom file normalization failed", err)
	}
	request, err := manager.audio.Request("test", normalized, scenario.HostPlan{}, scenario.Host{ID: "A"})
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range request.Config.MaterialFiles() {
		if !filepath.IsAbs(ref) {
			t.Fatal("center custom source was not resolved")
		}
	}
	if cfg.Allocations[0].PublisherAudioFiles[0] != "asset:"+uploaded[0].ID {
		t.Fatal("request rewrote source settings")
	}
}
