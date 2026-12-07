package worker

import (
	"testing"
	"time"
)

func TestRetestUsesFreshStateAndOriginalIdentity(t *testing.T) {
	c, _ := NewClient("http://localhost", DefaultApp, 0)
	s := NewService(c)
	e, _ := Simulation(1, 2, "123456789")
	s.receive(e)
	orig := s.tasks[e.TaskID]
	if _, err := s.retest(orig.ID); err == nil {
		t.Fatal("accepted pending test")
	}
	orig.State = "partial"
	orig.OK = 1
	orig.Failed = 1
	orig.succeeded[memberKey(orig.members[0])] = true
	orig.history = []requestRecord{{Seq: 1}}
	next, err := s.retest(orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	if next.ID == orig.ID || next.RTCTaskID != orig.ID || next.RunNumber != 2 || next.State != "queued" || next.OK+next.Failed != 0 {
		t.Fatal(next)
	}
	fresh := s.tasks[next.ID]
	if len(fresh.history) != 0 || len(s.admit(next.ID).remaining) != 2 || len(orig.history) != 1 || orig.OK != 1 || orig.State != "partial" {
		t.Fatal("retest overwrote or skipped results")
	}
	if _, err = s.retest(orig.ID); err == nil {
		t.Fatal("duplicate active retest")
	}
}

func TestExpiryRetainsResultsAndPreventsFurtherAdmission(t *testing.T) {
	c, _ := NewClient("http://localhost", DefaultApp, 0)
	s := NewService(c)
	e, _ := Simulation(1, 2, "123456789")
	e.ExpectedEndAt = time.Now().UTC().Add(2 * time.Minute)
	s.receive(e)
	orig := s.tasks[e.TaskID]
	if !orig.ExpiresAt.Equal(e.ExpectedEndAt) {
		t.Fatal("unexpected default window")
	}
	orig.State = "done"
	orig.OK = 2
	orig.history = []requestRecord{{Seq: 1}}
	clone, err := s.retest(orig.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !clone.ExpiresAt.Equal(orig.ExpiresAt) {
		t.Fatal("retest extended the receipt deadline")
	}
	active, m, opening := s.next()
	if active == nil {
		t.Fatal("member was not admitted before expiry")
	}
	s.expireLocked(orig.ExpiresAt)
	if j, _, _ := s.next(); j != nil {
		t.Fatal("another member admitted after expiry")
	}
	s.complete(active, m, opening, nil, nil)
	s.finishJobs()
	if s.tasks[clone.ID].State != "cleanable" || s.tasks[clone.ID].OK != 1 || orig.OK != 2 || len(orig.history) != 1 {
		t.Fatal("expiry lost the outcome or revived the task")
	}
	if s.start(orig.ID) == nil {
		t.Fatal("expired task started")
	}
	if _, err = s.retest(orig.ID); err == nil {
		t.Fatal("expired receipt retested")
	}
	if err := s.clean(orig.ID); err != nil || len(s.tasks) != 0 {
		t.Fatal("cleanup failed", err)
	}
	if fresh, _ := s.receive(e); fresh {
		t.Fatal("duplicate notification revived receipt")
	}
}
func mustReceived(t *testing.T, raw string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
