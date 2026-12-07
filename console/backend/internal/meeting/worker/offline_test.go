package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOfflineReusesOnlineIdentityAcrossRoomsAfterExit(t *testing.T) {
	var mu sync.Mutex
	online := map[string]http.Header{}
	offline := map[string]int{}
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/")
		if strings.HasSuffix(r.URL.Path, "/token") {
			fmt.Fprint(w, `{"code":0,"data":{"token":"participant-ticket-private"}}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/entry") {
			room, user := parts[7], parts[9]
			var body struct{ StreamUUID string }
			json.NewDecoder(r.Body).Decode(&body)
			fmt.Fprintf(w, `{"code":0,"data":{"localUser":{"userUuid":%q,"streamUuid":%q,"userToken":"local-private"},"room":{"roomInfo":{"roomUuid":%q}}}}`, user, body.StreamUUID, "actual-"+room)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/states/1") {
			mu.Lock()
			online[strings.TrimSuffix(r.URL.Path, "1")] = r.Header.Clone()
			mu.Unlock()
			fmt.Fprint(w, `{"code":0}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/exit") {
			fmt.Fprint(w, `{"code":0}`)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/states/0") {
			t.Errorf("unexpected request %s", r.URL.Path)
			fmt.Fprint(w, `{"code":99}`)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		key := strings.TrimSuffix(r.URL.Path, "0")
		offline[key]++
		expected := online[key]
		if expected == nil || r.Method != "PUT" {
			t.Errorf("used wrong internal room or method: %s %s", r.Method, r.URL.Path)
		}
		for _, name := range []string{"Authorization", "X-Agora_token", "X-Agora-Uid", "token"} {
			if r.Header.Get(name) != expected.Get(name) {
				t.Errorf("changed online credential %s", name)
			}
		}
		raw, _ := io.ReadAll(r.Body)
		if len(raw) != 0 {
			t.Error("offline unexpectedly sends a body")
		}
		if strings.Contains(r.URL.Path, "actual-123456782") && offline[key] == 1 {
			fmt.Fprint(w, `{"code":42,"msg":"temporary rejection"}`)
			return
		}
		fmt.Fprint(w, `{"code":0}`)
	}))
	defer gateway.Close()
	client, _ := NewClient(gateway.URL, DefaultApp, 0)
	service := NewService(client)
	service.settings.MemberRate = 30
	service.pacer.update(100)
	event, _ := Simulation(1, 2, "123456781")
	for _, p := range append([]participant{}, event.Manifest.Participants...) {
		p.RoomNumber = "123456782"
		p.ChannelIndex = 1
		event.Manifest.Participants = append(event.Manifest.Participants, p)
	}
	event.Manifest.ChannelCount = 2
	event.Manifest.ParticipantCount = 4
	if _, err := service.receive(event); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { service.run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	wait := func(check func(*taskData) bool) {
		t.Helper()
		for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
			service.mu.Lock()
			ok := check(service.tasks[event.TaskID])
			service.mu.Unlock()
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("queue did not complete")
	}
	if err := service.start(event.TaskID); err != nil {
		t.Fatal(err)
	}
	wait(func(t *taskData) bool { return t.State == "done" && t.LeaveAvailable == 4 })
	if err := service.startLeave(event.TaskID); err != nil {
		t.Fatal(err)
	}
	wait(func(t *taskData) bool { return t.LeaveState == "done" && t.LeaveAvailable == 0 })
	if err := service.startOffline(event.TaskID, []string{"not-a-member"}, 1, false); err == nil {
		t.Fatal("unknown UID accepted")
	}
	if err := service.startOffline(event.TaskID, []string{"10001"}, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := service.startOffline(event.TaskID, []string{"10001"}, 2, false); err == nil {
		t.Fatal("duplicate action accepted")
	}
	wait(func(t *taskData) bool { return t.OfflineState == "partial" && t.OfflineOK == 1 && t.OfflineFailed == 1 })
	if err := service.startOffline(event.TaskID, []string{"10001"}, 1, true); err != nil {
		t.Fatal(err)
	}
	wait(func(t *taskData) bool { return t.OfflineState == "done" && t.OfflineOK == 1 && t.OfflineFailed == 0 })
	mu.Lock()
	if len(offline) != 2 {
		t.Fatal("unselected UID sent offline", offline)
	}
	for path, calls := range offline {
		if !strings.Contains(path, "/users/10001/states/") {
			t.Error("selected wrong UID")
		}
		expected := 1
		if strings.Contains(path, "actual-123456782") {
			expected = 2
		}
		if calls != expected {
			t.Errorf("retry called %s %d times", path, calls)
		}
	}
	mu.Unlock()
	w := httptest.NewRecorder()
	service.Handler("", "secret").ServeHTTP(w, httptest.NewRequest("GET", "/api/jobs/"+event.TaskID+"/requests?view=offline", nil))
	if strings.Contains(w.Body.String(), "private") {
		t.Fatal("preview leaked credentials")
	}
	// A success receipt does not claim that the member is actually offline.
	if err := service.startOffline(event.TaskID, []string{"10001"}, 2, false); err != nil {
		t.Fatal("successful request prevented repeated offline request", err)
	}
	wait(func(t *taskData) bool { return t.OfflineState == "done" && t.OfflineOK == 2 })
}
