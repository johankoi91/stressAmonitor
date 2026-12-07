package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLeaveUsesEntryCredentialsAndRetriesOnlyFailedMembers(t *testing.T) {
	var mu sync.Mutex
	exits := map[string]int{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasSuffix(path, "/token") {
			fmt.Fprint(w, `{"code":0,"data":{"token":"ticket-private"}}`)
			return
		}
		if strings.HasSuffix(path, "/entry") {
			user := r.Header.Get("X-Agora-Uid")
			uid := user[len(user)-5:]
			fmt.Fprintf(w, `{"code":0,"data":{"localUser":{"userUuid":%q,"streamUuid":%q,"userToken":%q},"room":{"roomInfo":{"roomUuid":"actual-room"}}}}`, user, uid, "session-private-"+uid)
			return
		}
		if strings.HasSuffix(path, "/states/1") {
			fmt.Fprint(w, `{"code":0}`)
			return
		}
		prefix := "/cn/scene/apps/app/v1/rooms/actual-room/users/"
		if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, "/exit") || r.Method != "POST" {
			t.Errorf("bad exit %s %s", r.Method, path)
		}
		user := strings.TrimSuffix(strings.TrimPrefix(path, prefix), "/exit")
		var payload map[string]map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["cause"] == nil || len(payload["cause"]) != 0 || r.Header.Get("Authorization") != "agora token='ticket-private'" || r.Header.Get("token") != "session-private-"+user[len(user)-5:] || r.Header.Get("Content-Type") != "application/json" {
			t.Error("incorrect exit contract")
		}
		mu.Lock()
		defer mu.Unlock()
		exits[user]++
		if strings.HasSuffix(user, "10002") && exits[user] == 1 {
			fmt.Fprint(w, `{"code":31,"msg":"retry"}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"msg":"success"}`)
	}))
	defer api.Close()
	c, _ := NewClient(api.URL, "app", 0)
	s := NewService(c)
	s.settings.MemberRate = 30
	s.pacer.update(60)
	e, _ := Simulation(1, 2, "123456789")
	s.receive(e)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	wait := func(ready func(*taskData) bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			s.mu.Lock()
			ok := ready(s.tasks[e.TaskID])
			s.mu.Unlock()
			if ok {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("did not reach expected queue state")
	}
	if err := s.start(e.TaskID); err != nil {
		t.Fatal(err)
	}
	wait(func(j *taskData) bool { return j.State == "done" && j.LeaveAvailable == 2 })
	if err := s.startLeave(e.TaskID); err != nil {
		t.Fatal(err)
	}
	if s.startLeave(e.TaskID) == nil {
		t.Fatal("duplicate leave accepted")
	}
	wait(func(j *taskData) bool {
		return j.LeaveState == "partial" && j.LeaveOK == 1 && j.LeaveFailed == 1 && j.LeaveAvailable == 1
	})
	s.mu.Lock()
	s.terminateLocked(e.TaskID)
	s.terminateLocked(e.TaskID)
	s.mu.Unlock()
	wait(func(j *taskData) bool {
		return j.LeaveState == "done" && j.LeaveOK == 2 && j.LeaveAvailable == 0 && j.OK == 2 && j.State == "cleanable"
	})
	if s.startLeave(e.TaskID) == nil {
		t.Fatal("permitted repeating completed exits")
	}
	mu.Lock()
	defer mu.Unlock()
	if exits["10001"] != 1 || exits["10002"] != 2 {
		t.Fatal(exits)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, r := range s.tasks[e.TaskID].history {
		b, _ := json.Marshal(r.exchange)
		if strings.Contains(string(b), "ticket-private") || strings.Contains(string(b), "session-private") {
			t.Fatal("exposed credentials")
		}
		if r.Step == "离会" {
			count++
		}
	}
	if count != 3 {
		t.Fatalf("expected 3 exit records, got %d", count)
	}
}

func TestTerminalExitIncludesEntryAlreadyInFlight(t *testing.T) {
	for _, trigger := range []string{"ended", "deadline"} {
		t.Run(trigger, func(t *testing.T) {
			entered := make(chan struct{})
			release := make(chan struct{})
			var exits, online atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/token"):
					fmt.Fprint(w, `{"code":0,"data":{"token":"ticket"}}`)
				case strings.HasSuffix(r.URL.Path, "/entry"):
					close(entered)
					<-release
					fmt.Fprintf(w, `{"code":0,"data":{"localUser":{"userUuid":%q,"streamUuid":"10001","userToken":"session"},"room":{"roomInfo":{"roomUuid":"actual"}}}}`, r.Header.Get("X-Agora-Uid"))
				case strings.HasSuffix(r.URL.Path, "/exit"):
					exits.Add(1)
					fmt.Fprint(w, `{"code":0}`)
				default:
					online.Add(1)
					fmt.Fprint(w, `{"code":0}`)
				}
			}))
			defer server.Close()
			c, _ := NewClient(server.URL, "app", 0)
			s := NewService(c)
			s.settings.MemberRate = 30
			s.pacer.update(100)
			e, _ := Simulation(1, 2, "123456789")
			s.receive(e)
			if err := s.start(e.TaskID); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { s.run(ctx); close(done) }()
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer func() { unblock(); cancel(); <-done }()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("entry did not start")
			}
			if trigger == "ended" {
				e.Type = "rtc.task.ended"
				if _, err := s.receive(e); err != nil {
					t.Fatal(err)
				}
			} else {
				s.mu.Lock()
				s.tasks[e.TaskID].ExpiresAt = time.Now()
				s.expireLocked(time.Now())
				s.mu.Unlock()
			}
			if err := s.clean(e.TaskID); err == nil {
				t.Fatal("cleaned while entry was settling")
			}
			unblock()
			for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
				s.mu.Lock()
				j := s.tasks[e.TaskID].job
				s.mu.Unlock()
				if j.LeaveState == "done" {
					if j.LeaveTrigger != "rtc_stop" || j.LeaveOK != 1 || j.LeaveAvailable != 0 || exits.Load() != 1 || online.Load() != 0 {
						t.Fatal(j)
					}
					s.mu.Lock()
					s.terminateLocked(e.TaskID)
					queued := len(s.queue)
					s.mu.Unlock()
					if queued != 0 {
						t.Fatal("duplicate termination queued more exits")
					}
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("late entry was not automatically removed")
		})
	}
}
