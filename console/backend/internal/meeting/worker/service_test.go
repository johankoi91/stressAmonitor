package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMissingRoomRaceThenOnlineWithReturnedIdentity(t *testing.T) {
	steps := []string{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/conference/companys/v1/apaas/room/100001009/user/100000/role/2/token":
			steps = append(steps, "token")
			if r.URL.Query().Get("expire") != "86400" {
				t.Error("token expiration changed")
			}
			fmt.Fprint(w, `{"code":0,"data":{"token":"ticket"}}`)
		case p == "/cn/conference/apps/app/v1/rooms/100001009/users/100000/entry":
			if r.Header.Get("Authorization") != `agora token="ticket"` || r.Header.Get("X-Agora-Uid") != "100000" {
				t.Error("wrong participant headers")
			}
			var body struct {
				StreamUUID string
				Streams    []struct{ AudioState, VideoState int }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.StreamUUID != "100000" || len(body.Streams) != 1 || body.Streams[0].AudioState != 1 || body.Streams[0].VideoState != 0 {
				t.Error("wrong entry payload")
			}
			steps = append(steps, "entry")
			if len(steps) == 2 {
				w.WriteHeader(404)
				fmt.Fprint(w, `{"code":20404100}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"localUser":{"userUuid":"100000","streamUuid":100000,"userToken":"local"},"room":{"roomInfo":{"roomUuid":"internal-id"}}}}`)
		case p == "/conference/companys/v1/rooms":
			steps = append(steps, "create")
			w.WriteHeader(409)
			fmt.Fprint(w, `{"code":20409100}`)
		case p == "/cn/scene/apps/app/v1/rooms/internal-id/users/100000/states/1":
			if r.Header.Get("token") != "local" {
				t.Error("missing user token")
			}
			steps = append(steps, "online")
			fmt.Fprint(w, `{"code":0}`)
		case p == "/cn/scene/apps/app/v1/rooms/internal-id/users/100000/exit":
			steps = append(steps, "exit")
			fmt.Fprint(w, `{"code":0}`)
		default:
			t.Errorf("unexpected endpoint %q", p)
		}
	}))
	defer api.Close()
	c, _ := NewClient(api.URL, "app", 0)
	var session exitSession
	out, err := c.join(context.Background(), Member{Room: "100001009", UID: "100000", Audio: 1}, func(entered exitSession) { session = entered })
	if err == nil {
		err = c.exit(context.Background(), session)
	}
	if err != nil || out["roomUuid"] != "internal-id" || strings.Join(steps, ",") != "token,entry,create,entry,online,exit" {
		t.Fatalf("steps=%v result=%v err=%v", steps, out, err)
	}
}

func TestInMemoryQueueRetryHistoryAndWebhook(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/token") {
			fmt.Fprint(w, `{"code":0,"data":{"token":"test"}}`)
			return
		}
		user := r.Header.Get("X-Agora-Uid")
		if strings.HasSuffix(r.URL.Path, "/entry") {
			id := user[len(user)-5:]
			fmt.Fprintf(w, `{"code":0,"data":{"localUser":{"userUuid":%q,"streamUuid":%q},"room":{"roomInfo":{"roomUuid":"internal"}}}}`, user, id)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		calls[user]++
		if strings.HasSuffix(user, "10002") && calls[user] == 1 {
			fmt.Fprint(w, `{"code":42,"msg":"offline"}`)
			return
		}
		fmt.Fprint(w, `{"code":0}`)
	}))
	defer api.Close()
	c, _ := NewClient(api.URL, "app", 0)
	s := NewService(c)
	e, _ := Simulation(1, 2, "123456789")
	for i := 0; i < 2; i++ {
		fresh, err := s.receive(e)
		if err != nil || fresh != (i == 0) {
			t.Fatal(fresh, err)
		}
	}
	bad := httptest.NewRecorder()
	s.Handler("", "secret").ServeHTTP(bad, httptest.NewRequest("POST", "/api/events", strings.NewReader("{}")))
	if bad.Code != 401 {
		t.Fatal("webhook accepted missing credential")
	}
	runUntil := func(want string) {
		t.Helper()
		if err := s.start(e.TaskID); err != nil {
			t.Fatal(err)
		}
		if s.start(e.TaskID) == nil {
			t.Fatal("duplicate start")
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { s.run(ctx); close(done) }()
		defer func() { cancel(); <-done }()
		for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
			s.mu.Lock()
			state := s.tasks[e.TaskID].State
			s.mu.Unlock()
			if state == want {
				return
			}
			time.Sleep(time.Millisecond * 5)
		}
		t.Fatal("state did not reach", want)
	}
	runUntil("partial")
	runUntil("done")
	history := s.tasks[e.TaskID].history
	if len(history) != 9 || history[5].Code == nil || *history[5].Code != 42 || history[8].Attempt != 2 || history[8].State != "ok" {
		t.Fatalf("unexpected history: %+v", history)
	}
	empty := NewService(c)
	if len(empty.tasks) != 0 {
		t.Fatal("new service retained jobs")
	}
	page := httptest.NewRecorder()
	s.Handler("", "").ServeHTTP(page, httptest.NewRequest("GET", "/api/jobs/"+e.TaskID+"/requests?state=failed&uid=10002", nil))
	var records struct {
		Total int
		Items []requestRecord
	}
	if json.Unmarshal(page.Body.Bytes(), &records) != nil || records.Total != 1 || records.Items[0].Attempt != 1 || records.Items[0].Status != 200 {
		t.Fatal("invalid filtered history", page.Body.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if calls["10001"] != 1 || calls["10002"] != 2 {
		t.Fatal(calls)
	}
}
