package worker

import "testing"

func TestOfflineCredentialsSupersededByLaterEntry(t *testing.T) {
	c, _ := NewClient("http://localhost", DefaultApp, 0)
	s := NewService(c)
	e, _ := Simulation(1, 2, "123456789")
	s.receive(e)
	one := s.tasks[e.TaskID]
	m := one.members[0]
	// states/1 does not require local userToken; reuse the same optional headers.
	s.rememberEntry(one.ID, m, exitSession{internalRoom: "actual", user: m.User, apaasToken: "first"})
	if len(one.offlineTargets([]string{m.UID})) != 1 {
		t.Fatal("lost valid states/1 credentials without userToken")
	}
	one.State = "done"
	again, err := s.retest(one.ID)
	if err != nil {
		t.Fatal(err)
	}
	two := s.tasks[again.ID]
	s.rememberEntry(two.ID, m, exitSession{internalRoom: "actual", user: m.User, apaasToken: "new", userToken: "current"})
	if len(one.offlineTargets([]string{m.UID})) != 0 || len(two.offlineTargets([]string{m.UID})) != 1 {
		t.Fatal("kept a superseded member credential")
	}
}
