package control

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rtcstress/internal/agent"
	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
)

type audioTestSession struct {
	*fakeNodeRun
	emit func(worker.Event)
}

func (s audioTestSession) Send(c worker.Command) error {
	if c.Type == worker.AudioSnapshot {
		q := *c.Query
		wrong := q
		wrong.ID = "stale"
		s.emit(worker.Event{Type: worker.AudioSnapshot, Process: q.Process, Sample: &worker.AudioSample{AudioQuery: wrong, Error: "stale response"}})
		s.emit(worker.Event{Type: worker.AudioSnapshot, Process: q.Process, Sample: &worker.AudioSample{AudioQuery: q, Local: &worker.LocalAudioSample{At: time.Now(), RxBytes: 456}}})
	}
	return nil
}

func TestAudioSnapshotOverAgentConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	hub := NewHub(nil, time.Second)
	server := httptest.NewServer(hub)
	defer server.Close()
	defer hub.Close()
	defer cancel()
	ready := make(chan struct{})
	dir := t.TempDir()
	go agent.Run(ctx, agent.Options{Node: "B", Center: "ws" + strings.TrimPrefix(server.URL, "http"), WorkDir: dir, Start: func(_ context.Context, _ worker.Request, emit func(worker.Event)) (wire.TaskSession, error) {
		close(ready)
		return audioTestSession{&fakeNodeRun{done: make(chan error, 1)}, emit}, nil
	}})
	eventually(t, func() bool { return hub.Ready("B") })
	host := scenario.HostPlan{Host: "B", Processes: []scenario.Process{{ID: "B-001", Connections: []scenario.Connection{{Channel: "100000000", UID: 10, AudioSource: 0}, {Channel: "100000000", UID: 20, AudioSource: -1}}}}}
	r := &runState{ctx: ctx, task: Task{ID: "query-test", State: "running", Config: scenario.Defaults(), Plan: scenario.Plan{Hosts: []scenario.HostPlan{host}}}}
	m := &Manager{tasks: map[string]*runState{r.task.ID: r}}
	sess, err := hub.Start("B", worker.Request{TaskID: r.task.ID, Plan: host, Config: r.task.Config}, func(e worker.Event) {
		if e.Type == worker.AudioSnapshot {
			m.event(r, e)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	r.sessions = map[string]wire.TaskSession{"B": sess}
	select {
	case <-ready:
	case <-time.After(time.Second * 3):
		t.Fatal("agent did not start")
	}
	h := HTTP{Manager: m}
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"channel":"100000000","uid":20,"remoteUid":10}`))
	req.SetPathValue("id", r.task.ID)
	w := httptest.NewRecorder()
	h.audioSnapshot(w, req)
	var result worker.AudioSample
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Local == nil || result.Local.RxBytes != 456 || result.Remote != nil || result.Process != "B-001" || result.UID != 20 || result.RemoteUID != 10 || len(r.audioQueries) != 0 {
		t.Fatalf("snapshot %d %s", w.Code, w.Body.String())
	}
}
