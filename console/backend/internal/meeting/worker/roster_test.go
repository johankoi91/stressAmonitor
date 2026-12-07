package worker

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestReceiptBeforeStartGroupsRepeatedUIDByRoom(t *testing.T) {
	client, _ := NewClient("http://localhost", DefaultApp, 0)
	service := NewService(client)
	task := rtcTask{}
	if err := json.Unmarshal([]byte(`{"id":"run-test","startedAt":"2026-11-28T12:00:00Z","config":{"durationSec":300},"name":"test","state":"running","plan":{"hosts":[{"nodeId":"A","processes":[{"connections":[{"channel":"111111111","uid":10001,"audioSource":0},{"channel":"111111112","uid":10001,"audioSource":-1},{"channel":"111111111","uid":10002,"audioSource":-1}]}]}]}}`), &task); err != nil {
		t.Fatal(err)
	}
	event := task.event()
	for _, p := range event.Manifest.Participants {
		if p.UserUUID != p.StreamUUID {
			t.Fatalf("RTC user %q differs from stream %q", p.UserUUID, p.StreamUUID)
		}
	}
	fresh, err := service.receiveFrom(event, "rtc")
	if !fresh || err != nil {
		t.Fatal(fresh, err)
	}
	original := service.tasks[event.TaskID].Received
	if fresh, err = service.receiveFrom(event, "webhook"); fresh || err != nil {
		t.Fatal(fresh, err)
	}
	record := service.tasks[event.TaskID]
	if record.Source != "rtc" || record.Received != original || original == "" || record.State != "pending" {
		t.Fatal(record.job)
	}
	w := httptest.NewRecorder()
	service.Handler("", "").ServeHTTP(w, httptest.NewRequest("GET", "/api/jobs/run-test/roster", nil))
	var result struct{ Rooms []rosterRoom }
	if err = json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Rooms) != 2 || result.Rooms[0].Room != "111111111" || len(result.Rooms[0].UIDs) != 2 || result.Rooms[0].UIDs[1] != "10002" || result.Rooms[1].UIDs[0] != "10001" {
		t.Fatal(w.Body.String(), err)
	}
}

func TestLegacyRTCIdentityAtIntake(t *testing.T) {
	c, _ := NewClient("http://localhost", DefaultApp, 0)
	s := NewService(c)
	e, _ := Simulation(1, 2, "100001009")
	e.TaskID = "run-legacy"
	e.Manifest.Participants[0].UserUUID = "user-" + e.Manifest.Participants[0].StreamUUID
	e.Manifest.Participants[1].UserUUID = "custom-attendee"
	if _, err := s.receive(e); err != nil {
		t.Fatal(err)
	}
	members := s.tasks[e.TaskID].members
	if members[0].User != members[0].UID || members[1].User != "custom-attendee" {
		t.Fatal("unexpected participant identities")
	}
}
