package control

import (
	"testing"
	"time"

	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
)

func TestReportQualityAcrossPublishersProcessesAndReplay(t *testing.T) {
	start := time.Unix(123, 0).UTC()
	e := new(reportEvidence)
	// Two concurrent publishers and a listener in one channel make four subscriptions.
	a := worker.Event{Type: "report_quality", Host: "A", Process: "p1", At: start, Quality: &worker.QualityTotals{Joined: map[string]int{"room": 2}, Published: map[string]int{"room": 2}, Subscribed: 2, Covered: 2, FrozenStreams: 2, FrozenSum: 4, UpMS: 3000, UpSum: 3000, Delay: map[int]int64{10: 94}, Final: true}}
	b := worker.Event{Type: "report_quality", Host: "B", Process: "p2", At: start, Quality: &worker.QualityTotals{Joined: map[string]int{"room": 1}, Subscribed: 1, Covered: 1, FrozenStreams: 1, FrozenSum: 8, Delay: map[int]int64{800: 6}, Final: true}}
	e.observe(a)
	e.observe(b)
	e.observe(b)
	r := e.summarize(time.Minute, 2)
	if r.Expected != 4 || r.Subscribed != 3 || r.Covered != 3 || r.DelayP95 == nil || *r.DelayP95 != 800 || *r.Frozen != 4 || r.DownLoss != nil || *r.UpLoss != 1 || r.FinalProcesses != 2 {
		t.Fatal(r)
	}
	// An Agent snapshot carries both interruptions and the terminal quality counters.
	state := wire.NewState("task")
	state.Apply(a)
	since := start
	issue := worker.SDKIssue{Since: since, Steps: []worker.IssueStep{{Method: "OnReconnecting", At: since}}}
	ev := worker.Event{Type: "sdk_issue", Host: "A", Channel: "room", UID: 1, Process: "p1", At: since, Issue: &issue}
	state.Apply(ev)
	later := since.Add(3 * time.Second)
	recovered := issue
	recovered.RecoveredAt = &later
	ev.Issue = &recovered
	ev.At = later
	state.Apply(ev)
	second := issue
	second.Since = later.Add(time.Second)
	ev.Issue = &second
	ev.At = second.Since
	state.Apply(ev)
	for _, snapshot := range state.Snapshot("A").Events {
		if snapshot.Type == "sdk_issue" {
			e.incident(ConnectionIssue{SDKIssue: *snapshot.Issue, Node: "A", Channel: "room", UID: 1, At: snapshot.At})
		} else if snapshot.Type == "report_quality" {
			e.observe(snapshot)
		}
	}
	r = e.summarize(time.Minute, 2)
	if len(r.Incidents) != 2 || r.Incidents[0].RecoveredAt != nil || r.Incidents[1].RecoveredAt == nil || r.Expected != 4 {
		t.Fatal(r)
	}
}
