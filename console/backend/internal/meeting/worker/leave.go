package worker

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// Session credentials are deliberately private and never serialized in history or jobs.
type exitSession struct {
	internalRoom string
	user         string
	apaasToken   string
	userToken    string
}
type sessionOwner struct{ task, member string }
type sessionIdentity struct{ host, app, room, user string }

func (c *Client) exit(ctx context.Context, session exitSession) error {
	if session.apaasToken == "" || session.userToken == "" || session.internalRoom == "" || session.user == "" {
		return errors.New("离会凭据不完整")
	}
	path := "/cn/scene/apps/" + url.PathEscape(c.App) + "/v1/rooms/" + url.PathEscape(session.internalRoom) + "/users/" + url.PathEscape(session.user) + "/exit"
	headers := map[string]string{"Authorization": "agora token='" + session.apaasToken + "'", "token": session.userToken}
	return c.call(ctx, "离会", "POST", path, headers, obj{"cause": obj{}}, nil)
}

func (s *Service) rememberEntry(task string, m Member, session exitSession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[task]
	if t == nil {
		return
	}
	s.rememberOnlineCredentials(t, m, session)
	key := memberKey(m)
	identity := sessionIdentity{t.client.Host, t.client.App, session.internalRoom, session.user}
	// A later entry for the same user replaces the earlier session.
	if owner, ok := s.owners[identity]; ok {
		if prev := s.tasks[owner.task]; prev != nil {
			delete(prev.sessions, owner.member)
			prev.LeaveAvailable = len(prev.sessions)
		}
	}
	delete(s.owners, identity)
	if session.userToken == "" {
		if t.missingExit == nil {
			t.missingExit = make(map[string]bool)
		}
		t.missingExit[key] = true
		t.LeaveMissing = len(t.missingExit)
		return
	}
	delete(t.missingExit, key)
	t.LeaveMissing = len(t.missingExit)
	if t.sessions == nil {
		t.sessions = make(map[string]exitSession)
	}
	t.sessions[key] = session
	t.LeaveAvailable = len(t.sessions)
	s.owners[identity] = sessionOwner{task, key}
}

func busyLeaving(t *taskData) bool {
	return t.OfflineState == "queued" || t.OfflineState == "running" || t.LeaveState == "queued" || t.LeaveState == "running"
}

func (s *Service) startLeave(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	t := s.tasks[id]
	if t == nil {
		return errors.New("任务不存在")
	}
	if t.State != "done" && t.State != "partial" && t.State != "cleanable" {
		return errors.New("请等待本轮入会结束")
	}
	for _, other := range s.tasks {
		if other.RTCTaskID == t.RTCTaskID && (busyLeaving(other) || other.State == "running" || other.State == "queued") {
			return errors.New("本任务正在办理入会或离会")
		}
	}
	for _, a := range s.active {
		if s.tasks[a.id].RTCTaskID == t.RTCTaskID && a.live > 0 {
			return errors.New("请等待进行中的成员请求结束")
		}
	}
	if len(t.sessions) == 0 {
		return errors.New("本轮没有可用的离会凭据")
	}
	s.queueLeaveLocked(t, "manual")
	return nil
}

func (s *Service) queueLeaveLocked(t *taskData, trigger string) {
	t.LeaveTrigger = trigger
	t.LeaveState = "queued"
	t.LeaveFailed = 0
	t.leaveAttempt++
	s.queue = append(s.queue, t.ID)
}

func (s *Service) finishExit(j *activeJob, m Member, session exitSession, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[j.id]
	delete(s.busyMembers, admissionKey(j.client, m))
	j.live--
	if err != nil {
		t.LeaveFailed++
		return
	}
	key := memberKey(m)
	if t.sessions[key] == session {
		delete(t.sessions, key)
		delete(s.owners, sessionIdentity{j.client.Host, j.client.App, session.internalRoom, session.user})
	}
	t.LeaveOK++
	t.LeaveAvailable = len(t.sessions)
}

func admissionKey(c *Client, m Member) sessionIdentity {
	return sessionIdentity{c.Host, c.App, m.Room, m.User}
}

// A successful entry can still return a new userToken after the stop event.
// Wait for the admitted joins across all runs to settle, then schedule one exit
// for each remaining session owner through the normal rate-limited queue.
func (s *Service) scheduleTerminalLeavesLocked(root string) {
	if !s.pendingAutoLeave[root] {
		return
	}
	for _, a := range s.active {
		if !a.leaving && a.live > 0 && s.tasks[a.id].RTCTaskID == root {
			return
		}
	}
	for _, t := range s.tasks {
		if t.RTCTaskID == root && (t.OfflineState == "queued" || t.OfflineState == "running") {
			return
		}
	}
	delete(s.pendingAutoLeave, root)
	for _, t := range s.tasks {
		if t.RTCTaskID == root && len(t.sessions) > 0 && !busyLeaving(t) {
			s.queueLeaveLocked(t, "rtc_stop")
		}
	}
}
