package worker

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRangeUsesRosterPositionsAndPreservesReceipt(t *testing.T) {
	c, _ := NewClient("http://localhost", DefaultApp, 0)
	s := NewService(c)
	e, _ := Simulation(1, 2, "123456700")
	p := e.Manifest.Participants[0]
	p.RoomNumber = "999999999"
	p.ChannelIndex = 41
	e.Manifest.Participants = append([]participant{p}, e.Manifest.Participants...)
	e.Manifest.ParticipantCount = 3
	e.Manifest.ChannelCount = 2
	if _, err := s.receive(e); err != nil {
		t.Fatal(err)
	}
	h := s.Handler("", "secret")
	post := func(bounds string) int {
		body := `{"type":"meeting.join-range","taskId":"` + e.TaskID + `","action":"start",` + bounds + `}`
		req := httptest.NewRequest("POST", "/api/events", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if post(`"from":0`) != 400 || post(`"from":2,"to":2`) != 409 || s.tasks[e.TaskID].State != "pending" {
		t.Fatal("invalid range changed pending job")
	}
	if post(`"from":1,"to":1`) != 202 {
		t.Fatal("range rejected")
	}
	run := s.tasks[e.TaskID]
	if run.ReceiptRooms != 2 || run.ReceiptTotal != 3 || run.Rooms != 1 || run.Total != 1 {
		t.Fatal(run.job)
	}
	j, m, opening := s.next()
	if j == nil || m.Room != "999999999" {
		t.Fatal("used raw channel index or insertion order")
	}
	s.complete(j, m, opening, nil, nil)
	s.finishJobs()
	again, err := s.retestRange(run.ID, &RoomRange{From: 0, To: 0})
	if err != nil || again.Rooms != 1 || again.Total != 2 || s.tasks[again.ID].members[0].Room != "123456700" || run.Total != 1 {
		t.Fatal(again, err)
	}
	s.terminateLocked(e.TaskID)
	if _, err = s.retestRange(run.ID, &RoomRange{0, 0}); err == nil {
		t.Fatal("terminated RTC accepted new admission")
	}
}
