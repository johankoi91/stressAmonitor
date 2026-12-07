package worker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"

	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"regexp"
	"strconv"
	"strings"
	"sync"

	"time"
)

var taskID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,100}$`)

type participant struct {
	NodeID       string `json:"nodeId"`
	ChannelIndex int    `json:"channelIndex"`
	AudioSource  int    `json:"audioSource"`
	RoomNumber   string `json:"roomNumber"`
	StreamUUID   string `json:"streamUuid"`
	UserUUID     string `json:"userUuid"`
	UID          uint32 `json:"uid"`
	AudioState   *int   `json:"audioState"`
}
type manifest struct {
	ScenarioVersion  string        `json:"scenarioVersion"`
	SchemaVersion    int           `json:"schemaVersion"`
	ChannelCount     int           `json:"channelCount"`
	ParticipantCount int           `json:"participantCount"`
	Participants     []participant `json:"participants"`
}
type event struct {
	StartedAt     string    `json:"startedAt"`
	ExpectedEndAt time.Time `json:"expectedEndAt"`
	Type          string    `json:"type"`
	TaskID        string    `json:"taskId"`
	Name          string    `json:"name"`
	FinishedAt    string    `json:"finishedAt"`
	Manifest      manifest  `json:"manifest"`
}
type job struct {
	OfflineState  string `json:"offlineState,omitempty"`
	OfflineTotal  int    `json:"offlineTotal"`
	OfflineOK     int    `json:"offlineOk"`
	OfflineFailed int    `json:"offlineFailed"`

	LeaveTrigger   string `json:"leaveTrigger,omitempty"`
	LeaveMissing   int    `json:"leaveMissing"`
	LeaveAvailable int    `json:"leaveAvailable"`
	LeaveOK        int    `json:"leaveOk"`
	LeaveFailed    int    `json:"leaveFailed"`
	LeaveState     string `json:"leaveState,omitempty"`

	ReceiptRooms int        `json:"receiptRooms"`
	ReceiptTotal int        `json:"receiptTotal"`
	Selection    *RoomRange `json:"selection,omitempty"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	RTCTaskID    string     `json:"rtcTaskId"`
	RunNumber    int        `json:"runNumber"`
	Created      string     `json:"created"`
	Received     string     `json:"received"`
	Source       string     `json:"source"`
	TargetHost   string     `json:"targetHost"`
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Finished     string     `json:"finished"`
	State        string     `json:"state"`
	Rooms        int        `json:"rooms"`
	Total        int        `json:"total"`
	OK           int        `json:"ok"`
	Failed       int        `json:"failed"`
}
type taskData struct {
	onlineSessions        map[string]exitSession
	offlineAttempt        int
	offlineTargetsPending map[string]bool
	offlineFailures       map[string]bool

	missingExit  map[string]bool
	sessions     map[string]exitSession
	leaveAttempt int
	allMembers   []Member
	client       *Client
	job
	members   []Member
	succeeded map[string]bool
	failures  map[string]string
	attempt   int
	history   []requestRecord
}

func memberKey(m Member) string { return m.Room + "/" + m.UID }

type activeJob struct {
	offlining bool
	leaving   bool
	ctx       context.Context
	cancel    context.CancelFunc
	client    *Client
	attempt   int
	id        string
	remaining []Member
	live      int
	ready     map[string]bool
}
type Service struct {
	onlineOwners     map[sessionIdentity]sessionOwner
	pendingAutoLeave map[string]bool
	owners           map[sessionIdentity]sessionOwner
	busyMembers      map[sessionIdentity]bool
	closed           map[string]bool
	receivingAddr    string
	previews         previewCache
	settings         Settings
	settingsFile     string

	rtcOrigin, publicURL string
	pacer                requestPacer
	reschedule           chan struct{}

	StandalonePage string
	tasks          map[string]*taskData
	client         *Client
	mu             sync.Mutex
	queue          []string
	active         []*activeJob
	opening        map[string]bool
	started        []time.Time
	listener       obj
}

func NewService(client *Client) *Service {
	s := &Service{onlineOwners: make(map[sessionIdentity]sessionOwner), pendingAutoLeave: make(map[string]bool), owners: make(map[sessionIdentity]sessionOwner), busyMembers: make(map[sessionIdentity]bool),
		closed: map[string]bool{}, settings: Settings{
			Host: client.Host, AppID: client.App,
			MaxJobs: 2, MaxMembers: 12,
			MemberRate: 10, RequestRate: 36,
			TimeoutSec: 30,
		},
		reschedule: make(chan struct{}, 1),
		tasks:      make(map[string]*taskData),
		client:     client,
		opening:    map[string]bool{},
		listener:   obj{"state": "disabled"},
	}
	s.pacer.update(s.settings.RequestRate)
	return s
}

func (e event) validate() error {
	m := e.Manifest
	if (e.Type != "rtc.task.started" && e.Type != "rtc.task.ended" && e.Type != "rtc.task.completed") || !taskID.MatchString(e.TaskID) || m.SchemaVersion != 1 || len(m.Participants) == 0 || len(m.Participants) != m.ParticipantCount {
		return errors.New("任务或成员清单格式无效")
	}
	if e.Type == "rtc.task.started" {
		started, err := time.Parse(time.RFC3339Nano, e.StartedAt)
		if err != nil || (!e.ExpectedEndAt.IsZero() && !e.ExpectedEndAt.After(started)) {
			return errors.New("RTC 启动时间或预计结束时间无效")
		}
	}
	rooms := map[string]bool{}
	identities := map[string]bool{}
	for _, p := range m.Participants {
		key := p.RoomNumber + "/" + p.StreamUUID
		if !roomPattern.MatchString(p.RoomNumber) || p.UID == 0 || p.StreamUUID != strconv.FormatUint(uint64(p.UID), 10) || p.UserUUID == "" || p.AudioState == nil || (*p.AudioState != 0 && *p.AudioState != 1) || identities[key] {
			return errors.New("成员身份无效或同房间成员重复")
		}
		rooms[p.RoomNumber] = true
		identities[key] = true
	}
	if len(rooms) != m.ChannelCount {
		return errors.New("会议数量不符")
	}
	return nil
}
func (s *Service) receive(e event) (bool, error) { return s.receiveFrom(e, "webhook") }

func (s *Service) receiveFrom(e event, source string) (bool, error) {
	if err := e.validate(); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client.Host == "" {
		return false, errors.New("请先填写并保存目标会议服务地址")
	}
	wasClosed := s.closed[e.TaskID]
	terminalEvent := e.Type != "rtc.task.started"
	if terminalEvent {
		s.terminateLocked(e.TaskID)
	}
	if s.tasks[e.TaskID] != nil || wasClosed {
		return false, nil
	}
	received := time.Now().UTC()
	now := received.Format(time.RFC3339Nano)
	t := &taskData{client: s.client, job: job{ExpiresAt: e.ExpectedEndAt, RTCTaskID: e.TaskID, RunNumber: 1, Created: now, Source: source, Received: now, TargetHost: s.client.Host, ID: e.TaskID, Name: e.Name, Finished: e.FinishedAt, State: "pending", Rooms: e.Manifest.ChannelCount, Total: e.Manifest.ParticipantCount}, succeeded: map[string]bool{}, failures: map[string]string{}}
	for _, p := range e.Manifest.Participants {
		// Older RTC centers generated this exact alias. Normalize before
		// minting credentials; already-issued exit sessions keep their identity.
		if strings.HasPrefix(e.TaskID, "run-") && p.UserUUID == "user-"+p.StreamUUID {
			p.UserUUID = p.StreamUUID
		}
		t.members = append(t.members, Member{NodeID: p.NodeID, ChannelIndex: p.ChannelIndex, Room: p.RoomNumber, UID: p.StreamUUID, User: p.UserUUID, Audio: *p.AudioState})
	}
	if terminalEvent {
		t.State = "cleanable"
	}
	t.allMembers = t.members
	t.ReceiptRooms = t.Rooms
	t.ReceiptTotal = t.Total
	s.tasks[e.TaskID] = t
	return true, nil
}
func Simulation(rooms, people int, room string) (event, error) {
	if (rooms != 1 || people != 2) && (rooms != 200 || people != 5) {
		return event{}, errors.New("模拟规模无效")
	}
	first := 0
	if room != "" {
		var err error
		first, err = strconv.Atoi(room)
		if err != nil || !roomPattern.MatchString(room) || first+rooms-1 > 999999999 {
			return event{}, errors.New("模拟会议号无效")
		}
	}
	var b [16]byte
	rand.Read(b[:])
	if first == 0 {
		first = 100000000 + int(binary.BigEndian.Uint32(b[:4])%uint32(900000001-rooms))
	}
	e := event{Type: "rtc.task.started", StartedAt: time.Now().UTC().Format(time.RFC3339Nano), TaskID: "sim-" + hex.EncodeToString(b[:]), Name: fmt.Sprintf("模拟 RTC 启动 · %d 场 × %d 人 · %d", rooms, people, first), FinishedAt: time.Now().UTC().Format(time.RFC3339Nano), Manifest: manifest{SchemaVersion: 1, ChannelCount: rooms, ParticipantCount: rooms * people}}
	for r := 0; r < rooms; r++ {
		room := strconv.Itoa(first + r)
		for j := 0; j < people; j++ {
			uid := uint32(10001 + j)
			stream := strconv.Itoa(int(uid))
			audio := 0
			if j == 0 || people == 5 && j == 1 {
				audio = 1
			}
			source := -1
			if audio == 1 {
				source = j
			}
			e.Manifest.Participants = append(e.Manifest.Participants, participant{"A", r, source, room, stream, stream, uid, &audio})
		}
	}
	e.Manifest.version()
	return e, nil
}

func (m *manifest) version() {
	data, _ := json.Marshal(m.Participants)
	sum := sha256.Sum256(data)
	m.ScenarioVersion = hex.EncodeToString(sum[:])
}

func (s *Service) start(id string) error { return s.startRange(id, nil) }
func (s *Service) startRange(id string, selection *RoomRange) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	t := s.tasks[id]
	if t == nil || (t.State != "pending" && t.State != "partial") {
		return errors.New("该任务当前不能开始")
	}
	if t.State == "partial" && selection != nil {
		return errors.New("重试失败成员时不能更改会议范围")
	}
	for _, other := range s.tasks {
		if other.RTCTaskID == t.RTCTaskID && busyLeaving(other) {
			return errors.New("本任务正在办理离会")
		}
	}
	if err := t.chooseRooms(selection); err != nil {
		return err
	}
	t.State = "queued"
	clear(t.failures)
	t.Failed = 0
	t.attempt++
	s.queue = append(s.queue, id)
	return nil
}

// retest takes the pinned roster and client from the original receipt. Each
// run has its own queue, member results, and HTTP request sequence.
func (s *Service) retest(id string) (job, error) { return s.retestRange(id, nil) }
func (s *Service) retestRange(id string, selection *RoomRange) (job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	prev := s.tasks[id]
	if prev == nil || (prev.State != "done" && prev.State != "partial") {
		return job{}, errors.New("请在本轮测试结束后再次入会")
	}
	number := prev.RunNumber + 1
	for _, other := range s.tasks {
		if other.RTCTaskID != prev.RTCTaskID {
			continue
		}
		if other.State == "queued" || other.State == "running" || busyLeaving(other) {
			return job{}, errors.New("此任务已有入会测试正在执行")
		}
		if other.RunNumber >= number {
			number = other.RunNumber + 1
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return job{}, err
	}
	next := prev.job
	next.ID = "retest-" + hex.EncodeToString(nonce[:])
	next.RunNumber = number
	next.Created = time.Now().UTC().Format(time.RFC3339Nano)
	next.State = "queued"
	next.OK, next.Failed = 0, 0
	next.OfflineState = ""
	next.OfflineTotal, next.OfflineOK, next.OfflineFailed = 0, 0, 0
	next.LeaveState = ""
	next.LeaveTrigger = ""
	next.LeaveAvailable, next.LeaveOK, next.LeaveFailed, next.LeaveMissing = 0, 0, 0, 0
	run := &taskData{job: next, client: prev.client, allMembers: prev.allMembers, members: prev.members, attempt: 1, succeeded: map[string]bool{}, failures: map[string]string{}}
	if err := run.chooseRooms(selection); err != nil {
		return job{}, err
	}
	s.tasks[next.ID] = run
	s.queue = append(s.queue, next.ID)
	return run.job, nil
}
func (s *Service) admit(id string) *activeJob {
	t := s.tasks[id]
	j := &activeJob{client: t.client, id: id, attempt: t.attempt, ready: map[string]bool{}}
	j.offlining = t.OfflineState == "queued"
	j.leaving = t.LeaveState == "queued" || j.offlining
	if j.leaving {
		j.attempt = t.leaveAttempt
	}
	if j.offlining {
		j.attempt = t.offlineAttempt
	}
	for _, m := range t.members {
		if j.offlining {
			if t.offlineTargetsPending[memberKey(m)] {
				j.remaining = append(j.remaining, m)
			}
			continue
		}
		_, canLeave := t.sessions[memberKey(m)]
		if (j.leaving && canLeave) || (!j.leaving && !t.succeeded[memberKey(m)]) {
			j.remaining = append(j.remaining, m)
		}
	}
	j.ctx, j.cancel = context.WithCancel(context.Background())
	if j.offlining {
		t.OfflineState = "running"
		t.offlineTargetsPending = nil
	} else if j.leaving {
		t.LeaveState = "running"
	} else {
		t.State = "running"
	}
	return j
}
func (s *Service) next() (j *activeJob, m Member, opening bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	for len(s.active) < s.settings.MaxJobs && len(s.queue) > 0 {
		a := s.admit(s.queue[0])
		s.queue = s.queue[1:]
		s.active = append(s.active, a)
	}
	live := 0
	for _, a := range s.active {
		live += a.live
	}
	if live >= s.settings.MaxMembers {
		return
	}
	for idx, a := range s.active {
		for i, v := range a.remaining {
			if (!a.leaving && s.opening[v.Room]) || s.busyMembers[admissionKey(a.client, v)] {
				continue
			}
			s.busyMembers[admissionKey(a.client, v)] = true
			opening = !a.leaving && !a.ready[v.Room]
			if opening {
				s.opening[v.Room] = true
			}
			if i == 0 {
				a.remaining = a.remaining[1:]
			} else {
				a.remaining = append(a.remaining[:i], a.remaining[i+1:]...)
			}
			a.live++
			s.active = append(append(s.active[:idx], s.active[idx+1:]...), a)
			now := time.Now()
			for len(s.started) > 0 && now.Sub(s.started[0]) >= 10*time.Second {
				s.started = s.started[1:]
			}
			s.started = append(s.started, now)
			return a, v, opening
		}
	}
	return
}
func (s *Service) complete(j *activeJob, m Member, opening bool, result obj, cause error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if opening {
		delete(s.opening, m.Room)
	}
	j.live--
	delete(s.busyMembers, admissionKey(j.client, m))
	t := s.tasks[j.id]
	key := memberKey(m)
	if cause != nil {
		t.failures[key] = cause.Error()
		t.Failed++
	} else {
		t.succeeded[key] = true
		t.OK++
		j.ready[m.Room] = true
	}
	s.scheduleTerminalLeavesLocked(t.RTCTaskID)
}

// The RTC deadline also closes admission if the final webhook is delayed.
func (s *Service) expireLocked(now time.Time) {
	for _, t := range s.tasks {
		if !s.closed[t.RTCTaskID] && !t.ExpiresAt.IsZero() && !now.Before(t.ExpiresAt) {
			s.terminateLocked(t.RTCTaskID)
		}
	}
}
func (s *Service) terminateLocked(root string) {
	if s.closed[root] {
		return
	}
	s.closed[root] = true
	s.pendingAutoLeave[root] = true
	for _, t := range s.tasks {
		if t.RTCTaskID == root {
			t.State = "cleanable"
		}
	}
	waiting := s.queue[:0]
	for _, id := range s.queue {
		if s.tasks[id].RTCTaskID != root || busyLeaving(s.tasks[id]) {
			waiting = append(waiting, id)
		}
	}
	s.queue = waiting
	for _, a := range s.active {
		if s.tasks[a.id].RTCTaskID == root && !a.leaving {
			a.remaining = nil
			a.cancel()
		}
	}
	s.scheduleTerminalLeavesLocked(root)
}
func (s *Service) clean(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	t := s.tasks[id]
	if t == nil {
		return nil
	}
	if t.State != "cleanable" {
		return errors.New("RTC 任务仍在运行")
	}
	root := t.RTCTaskID
	for _, other := range s.tasks {
		if other.RTCTaskID == root && busyLeaving(other) {
			return errors.New("正在办理离会，请稍后清理")
		}
	}
	for _, a := range s.active {
		if s.tasks[a.id].RTCTaskID == root && a.live > 0 {
			return errors.New("正在取消入会请求，请稍后清理")
		}
	}
	active := s.active[:0]
	for _, a := range s.active {
		if s.tasks[a.id].RTCTaskID != root {
			active = append(active, a)
		}
	}
	s.active = active
	released := map[*bodyPreview]bool{}
	for key, task := range s.tasks {
		if task.RTCTaskID != root {
			continue
		}
		for _, r := range task.history {
			if r.exchange != nil {
				released[&r.exchange.Request] = true
				released[&r.exchange.Response] = true
			}
		}
		for _, ses := range task.onlineSessions {
			delete(s.onlineOwners, sessionIdentity{task.client.Host, task.client.App, ses.internalRoom, ses.user})
		}
		for _, ses := range task.sessions {
			delete(s.owners, sessionIdentity{task.client.Host, task.client.App, ses.internalRoom, ses.user})
		}
		delete(s.tasks, key)
	}
	for el := s.previews.order.Front(); el != nil; {
		next := el.Next()
		p := el.Value.(*bodyPreview)
		if released[p] {
			s.previews.order.Remove(el)
			s.previews.size -= len(p.Text)
		}
		el = next
	}
	return nil
}
func (s *Service) finishJobs() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 0; i < len(s.active); {
		a := s.active[i]
		if len(a.remaining) > 0 || a.live > 0 {
			i++
			continue
		}
		t := s.tasks[a.id]
		if a.offlining {
			if t.OfflineFailed > 0 {
				t.OfflineState = "partial"
			} else {
				t.OfflineState = "done"
			}
		} else if a.leaving {
			if t.LeaveFailed > 0 {
				t.LeaveState = "partial"
			} else {
				t.LeaveState = "done"
			}
		} else if t.State == "cleanable" {
			// Keep the expiry visible after the last in-flight member leaves.
		} else if t.Failed > 0 {
			t.State = "partial"
		} else {
			t.State = "done"
		}
		a.cancel()
		s.active = append(s.active[:i], s.active[i+1:]...)
		if a.offlining {
			s.scheduleTerminalLeavesLocked(t.RTCTaskID)
		}
	}
}
func (s *Service) run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	last := time.Now()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		s.mu.Lock()
		interval := time.Second / time.Duration(s.settings.MemberRate)
		s.mu.Unlock()
		timer.Reset(max(time.Until(last.Add(interval)), 0))
		select {
		case <-ctx.Done():
			return
		case <-s.reschedule:
			timer.Stop()
			continue
		case <-timer.C:
		}
		last = time.Now()
		s.finishJobs()
		j, m, opening := s.next()
		if j == nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			memberCtx, cancel := context.WithCancel(j.ctx)
			stop := context.AfterFunc(ctx, cancel)
			defer cancel()
			defer stop()
			requestCtx := withRecorder(memberCtx, s, j, m)
			if j.offlining {
				s.mu.Lock()
				session, ok := s.tasks[j.id].onlineSessions[memberKey(m)]
				s.mu.Unlock()
				var err error
				if ok {
					err = j.client.setOffline(requestCtx, session)
				} else {
					err = errors.New("原上线凭据已失效或被后续入会覆盖")
				}
				s.finishOffline(j, m, err)
				return
			}
			if j.leaving {
				s.mu.Lock()
				session, ok := s.tasks[j.id].sessions[memberKey(m)]
				s.mu.Unlock()
				if ok {
					err := j.client.exit(requestCtx, session)
					s.finishExit(j, m, session, err)
				} else {
					s.mu.Lock()
					delete(s.busyMembers, admissionKey(j.client, m))
					j.live--
					s.mu.Unlock()
				}
				return
			}
			result, err := j.client.join(requestCtx, m, func(session exitSession) { s.rememberEntry(j.id, m, session) })
			s.complete(j, m, opening, result, err)
		}()
	}
}
