package control

import (
	"testing"
	"time"

	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
)

// Simulate losing live events and receiving the same Agent snapshot twice.
func TestSDKIssueReplayAndTimeoutScope(t *testing.T) {
	m := &Manager{}
	r := &runState{
		task:      Task{ID: "run-1", Plan: scenario.Plan{Hosts: []scenario.HostPlan{{Host: "B", NodeID: "C", NodeAddress: "10.0.0.3"}}}},
		expected:  map[string]bool{"B/room/1": true, "B/room/2": true, "B/room/3": true, "B/room/4": true},
		connected: map[string]bool{}, joined: map[string]bool{}, processes: map[string]ProcessState{},
		tx: map[string]uint64{}, rx: map[string]uint64{}, audio: map[string]uint64{},
	}
	at := time.Now().UTC()
	state := wire.NewState(r.task.ID)
	send := func(kind string, uid uint64, d *worker.SDKIssue) {
		state.Apply(worker.Event{Type: kind, At: at, Host: "B", Process: "B-001", PID: 1234, Channel: "room", UID: uid, Issue: d})
	}
	send("process_started", 0, nil)
	for _, uid := range []uint64{1, 2, 3} {
		send("sdk_joining", uid, &worker.SDKIssue{Service: 2, Connection: int(uid)})
	}
	send("connected", 1, nil)
	code := 0
	restored := at.Add(2 * time.Second)
	send("sdk_issue", 2, &worker.SDKIssue{Kind: "disconnected", Service: 2, Connection: 2, Code: &code, Since: at, RecoveredAt: &restored})
	send("connected", 2, nil)
	send("sdk_ready_timeout", 0, nil)
	for i := 0; i < 2; i++ {
		m.event(r, worker.Event{Type: "snapshot", Host: "B", Snapshot: state.Snapshot("C").Events})
	}
	rows := m.snapshotLocked(r).ConnectionIssues
	if len(rows) != 2 {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	for _, row := range rows {
		if row.Node != "C" || row.Address != "10.0.0.3" || row.PID != 1234 || row.Service != 2 || row.Process != "B-001" || row.Channel != "room" || row.Connection != int(row.UID) {
			t.Fatalf("wrong location: %+v", row)
		}
		switch row.UID {
		case 2:
			if row.Kind != "disconnected" || row.Code == nil || *row.Code != 0 || row.RecoveredAt == nil || row.RecoveredAt.Sub(row.Since) != 2*time.Second {
				t.Fatal(row)
			}
		case 3:
			if row.Kind != "timeout" || row.Code != nil {
				t.Fatal(row)
			}
		default:
			t.Fatal(row)
		}
	}
}
