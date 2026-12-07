package worker

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (s *Service) overview(public string) (obj, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	jobs := make([]job, 0, len(s.tasks))
	for _, t := range s.tasks {
		jobs = append(jobs, t.job)
	}
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].Created == jobs[j].Created {
			return jobs[i].ID > jobs[j].ID
		}
		return jobs[i].Created > jobs[j].Created
	})
	byTask := map[string]int{}
	live := 0
	for _, a := range s.active {
		if !a.leaving {
			byTask[a.id] = a.live
		}
		live += a.live
	}
	count := 0
	for _, t := range s.started {
		if time.Since(t) < 10*time.Second {
			count++
		}
	}
	return obj{"host": s.client.Host, "jobs": jobs, "rtcUrl": public, "listener": s.listener, "limits": obj{"maxJobs": s.settings.MaxJobs, "maxMembers": s.settings.MaxMembers, "memberRate": s.settings.MemberRate, "requestRate": s.settings.RequestRate, "inFlight": live, "membersPerSecond": float64(count) / 10, "byTask": byTask}}, nil
}

func (s *Service) failures(id string) ([]obj, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := []obj{}
	if t := s.tasks[id]; t != nil {
		for _, m := range t.members {
			if detail, ok := t.failures[memberKey(m)]; ok {
				list = append(list, obj{"room": m.Room, "uid": m.UID, "detail": detail})
				if len(list) == 50 {
					break
				}
			}
		}
	}
	return list, nil
}

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func reply(w http.ResponseWriter, value any, err error) {
	if err != nil {
		log.Print(err)
		send(w, 500, obj{"error": "会议记录读取失败"})
		return
	}
	send(w, 200, value)
}
func (s *Service) Handler(public, secret string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", s.configHandler)
	mux.HandleFunc("PUT /api/config", s.configHandler)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if public == "" && s.StandalonePage != "" {
			http.ServeFile(w, r, s.StandalonePage)
			return
		}
		http.Redirect(w, r, public+"/#meeting", http.StatusFound)
	})
	mux.HandleFunc("GET /api/jobs", func(w http.ResponseWriter, r *http.Request) { v, err := s.overview(public); reply(w, v, err) })
	mux.HandleFunc("GET /api/jobs/{id}/roster", s.roster)
	mux.HandleFunc("GET /api/jobs/{id}/requests", s.requestPage)
	mux.HandleFunc("GET /api/jobs/{id}/failures", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.failures(r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("POST /api/jobs/{id}/clean", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Meeting-Action") != "clean" {
			send(w, 403, obj{"error": "请从后台页面执行"})
			return
		}
		if err := s.clean(r.PathValue("id")); err != nil {
			send(w, 409, obj{"error": err.Error()})
			return
		}
		send(w, 200, obj{"cleaned": true})
	})
	mux.HandleFunc("POST /api/jobs/{id}/end-simulation", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Meeting-Action") != "end-simulation" {
			send(w, 403, obj{"error": "请从后台页面执行"})
			return
		}
		s.mu.Lock()
		t := s.tasks[r.PathValue("id")]
		ok := t != nil && t.Source == "simulation"
		if ok {
			s.terminateLocked(t.RTCTaskID)
		}
		s.mu.Unlock()
		if !ok {
			send(w, 409, obj{"error": "只支持模拟任务"})
			return
		}
		send(w, 200, obj{"ended": true})
	})
	mux.HandleFunc("POST /api/jobs/{id}/leave", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Meeting-Action") != "leave" {
			send(w, 403, obj{"error": "请从任务操作触发离会"})
			return
		}
		if err := s.startLeave(r.PathValue("id")); err != nil {
			send(w, 409, obj{"error": err.Error()})
			return
		}
		send(w, 202, obj{"queued": true})
	})
	mux.HandleFunc("POST /api/jobs/{id}/retest", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Meeting-Action") != "retest" {
			send(w, 403, obj{"error": "请从后台页面执行"})
			return
		}
		next, err := s.retest(r.PathValue("id"))
		if err != nil {
			send(w, 409, obj{"error": err.Error()})
			return
		}
		send(w, 202, next)
	})
	mux.HandleFunc("POST /api/jobs/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Meeting-Action") != "start" {
			send(w, 403, obj{"error": "请从后台页面执行"})
			return
		}
		if err := s.start(r.PathValue("id")); err != nil {
			send(w, 409, obj{"error": err.Error()})
			return
		}
		send(w, 202, obj{"started": true})
	})
	mux.HandleFunc("POST /api/events", func(w http.ResponseWriter, r *http.Request) {
		var e event
		source := "webhook"
		if r.Header.Get("X-Meeting-Action") == "simulate" {
			source = "simulation"
			if r.Header.Get("X-Meeting-Scenario") == "200x5" {
				e, _ = Simulation(200, 5, "")
			} else {
				e, _ = Simulation(1, 2, "")
			}
		} else {
			authorized := secret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+secret)) == 1
			if !authorized && (r.ContentLength < 1 || r.ContentLength > 2048 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json")) {
				send(w, 401, obj{"error": "通知密钥无效"})
				return
			}
			if strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]) != "application/json" {
				send(w, 415, obj{"error": "需要 JSON 通知"})
				return
			}
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
			if err != nil {
				send(w, 413, obj{"error": "通知过大"})
				return
			}
			if s.offlineCommand(w, b) {
				return
			}
			if s.handleRangeCommand(w, b) {
				return
			}
			if !authorized {
				send(w, 401, obj{"error": "通知密钥无效"})
				return
			}
			if json.Unmarshal(b, &e) != nil {
				send(w, 400, obj{"error": "通知格式无效"})
				return
			}
		}
		fresh, err := s.receiveFrom(e, source)
		if err != nil {
			send(w, 400, obj{"error": err.Error()})
			return
		}
		status := 200
		if fresh {
			status = 201
		}
		send(w, status, obj{"received": true, "new": fresh, "taskId": e.TaskID})
	})
	return mux
}

type rtcTask struct {
	Config struct {
		DurationSec   int     `json:"durationSec"`
		NotifyAddress *string `json:"notifyAddress"`
	}
	ID, Name, State, StartedAt, FinishedAt string
	Plan                                   struct {
		Hosts []struct {
			NodeID, Host string
			Processes    []struct {
				Connections []struct {
					Channel     string
					UID         uint32
					AudioSource int
				}
			}
		}
	}
}

func (e rtcTask) event() event {
	out := event{Type: "rtc.task.completed", TaskID: e.ID, Name: e.Name, FinishedAt: e.FinishedAt, Manifest: manifest{SchemaVersion: 1}}
	if e.State == "running" {
		out.Type = "rtc.task.started"
		out.StartedAt = e.StartedAt
		if at, err := time.Parse(time.RFC3339Nano, e.StartedAt); err == nil && e.Config.DurationSec > 0 {
			out.ExpectedEndAt = at.Add(time.Duration(e.Config.DurationSec) * time.Second)
		}
	} else {
		out.Type = "rtc.task.ended"
	}
	rooms := map[string]int{}
	for _, h := range e.Plan.Hosts {
		for _, p := range h.Processes {
			for _, c := range p.Connections {
				idx, found := rooms[c.Channel]
				if !found {
					idx = len(rooms)
					rooms[c.Channel] = idx
				}
				node := h.NodeID
				if node == "" {
					node = h.Host
				}
				uid := strconv.FormatUint(uint64(c.UID), 10)
				audio := 0
				if c.AudioSource >= 0 {
					audio = 1
				}
				out.Manifest.Participants = append(out.Manifest.Participants, participant{node, idx, c.AudioSource, c.Channel, uid, uid, c.UID, &audio})
			}
		}
	}
	out.Manifest.ChannelCount = len(rooms)
	out.Manifest.ParticipantCount = len(out.Manifest.Participants)
	out.Manifest.version()
	return out
}
func (s *Service) watch(ctx context.Context, base string) {
	client := &http.Client{Timeout: 4 * time.Second}
	get := func(path string, out any) error {
		req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(base, "/")+path, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("RTC HTTP %d", resp.StatusCode)
		}
		return json.NewDecoder(resp.Body).Decode(out)
	}
	var last string
	poll := func() error {
		var t *rtcTask
		if err := get("/api/tasks/current", &t); err != nil {
			return err
		}
		if t == nil {
			return nil
		}
		key := t.ID + "/" + t.State
		if key == last {
			return nil
		}
		switch t.State {
		case "running":
			if t.Config.NotifyAddress == nil {
				if _, err := s.receiveFrom(t.event(), "rtc"); err != nil {
					return err
				}
			}
		case "stopping", "stopped", "failed", "interrupted", "completed":
			s.mu.Lock()
			if s.tasks[t.ID] != nil {
				s.terminateLocked(t.ID)
			}
			s.mu.Unlock()
		}
		last = key
		return nil
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		state := "connected"
		if err := poll(); err != nil {
			state = "unavailable"
		}
		s.mu.Lock()
		s.listener = obj{"state": state, "lastChecked": time.Now().UTC()}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Start runs only meeting scheduling and RTC observation, without a listener.
// The center mounts Handler on its existing HTTP server.
func (s *Service) Start(parent context.Context, addr, rtc, public string) func() {
	s.receivingAddr = addr
	s.rtcOrigin = rtc
	s.publicURL = public
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); s.run(ctx) }()
	if rtc != "" {
		wg.Add(1)
		go func() { defer wg.Done(); s.watch(ctx, rtc) }()
	}
	return func() { cancel(); wg.Wait() }
}

func (s *Service) Serve(parent context.Context, addr, rtc, public, secret string) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	stop := s.Start(ctx, addr, rtc, public)
	defer stop()
	server := &http.Server{Handler: s.Handler(public, secret), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second}
	closed := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdown, stop := context.WithTimeout(context.Background(), 8*time.Second)
		defer stop()
		server.Shutdown(shutdown)
		close(closed)
	}()
	err = server.Serve(listener)
	cancel()
	<-closed
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
