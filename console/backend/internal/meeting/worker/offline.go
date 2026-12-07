package worker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"time"
)

// setOffline uses exactly the identity and headers used by states/1.
// Credentials are only kept in worker memory, never returned by a history API.
func (c *Client) setOffline(ctx context.Context, session exitSession) error {
	if session.internalRoom == "" || session.user == "" || session.apaasToken == "" {
		return errors.New("缺少上报在线时的成员凭据")
	}
	headers := map[string]string{
		"Authorization": `agora token="` + session.apaasToken + `"`,
		"X-Agora_token": session.apaasToken,
		"X-Agora-Uid":   session.user,
	}
	if session.userToken != "" {
		headers["token"] = session.userToken
	}
	path := "/cn/scene/apps/" + url.PathEscape(c.App) + "/v1/rooms/" + url.PathEscape(session.internalRoom) + "/users/" + url.PathEscape(session.user) + "/states/0"
	return c.call(ctx, "上报下线", "PUT", path, headers, nil, nil)
}

func (s *Service) rememberOnlineCredentials(t *taskData, m Member, session exitSession) {
	identity := sessionIdentity{t.client.Host, t.client.App, session.internalRoom, session.user}
	if owner, ok := s.onlineOwners[identity]; ok {
		if prev := s.tasks[owner.task]; prev != nil {
			delete(prev.onlineSessions, owner.member)
		}
	}
	if t.onlineSessions == nil {
		t.onlineSessions = make(map[string]exitSession)
	}
	key := memberKey(m)
	t.onlineSessions[key] = session
	s.onlineOwners[identity] = sessionOwner{t.ID, key}
}

type offlineUID struct {
	UID       string `json:"uid"`
	Available int    `json:"available"`
	Missing   int    `json:"missing"`
	Failed    int    `json:"failed"`
}

func (t *taskData) offlineTargets(uids []string) map[string]bool {
	selected := make(map[string]bool, len(uids))
	for _, uid := range uids {
		selected[uid] = true
	}
	targets := make(map[string]bool)
	for _, m := range t.members {
		if len(selected) > 0 && !selected[m.UID] {
			continue
		}
		if _, ok := t.onlineSessions[memberKey(m)]; ok {
			targets[memberKey(m)] = true
		}
	}
	return targets
}
func (s *Service) offlinePreview(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[r.PathValue("id")]
	if t == nil {
		send(w, 404, obj{"error": "任务不存在"})
		return
	}
	groups := map[string]*offlineUID{}
	for _, m := range t.members {
		group := groups[m.UID]
		if group == nil {
			group = &offlineUID{UID: m.UID}
			groups[m.UID] = group
		}
		if _, ok := t.onlineSessions[memberKey(m)]; ok {
			group.Available++
			if t.offlineFailures[memberKey(m)] {
				group.Failed++
			}
		} else {
			group.Missing++
		}
	}
	rows := make([]offlineUID, 0, len(groups))
	for _, v := range groups {
		rows = append(rows, *v)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].UID < rows[j].UID })
	send(w, 200, obj{"uids": rows, "targetHost": t.client.Host, "appId": t.client.App, "count": len(t.onlineSessions)})
}

func (s *Service) startOffline(id string, uids []string, count int, retry bool) error {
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
			return errors.New("本任务有操作正在执行")
		}
	}
	for _, a := range s.active {
		if s.tasks[a.id].RTCTaskID == t.RTCTaskID && a.live > 0 {
			return errors.New("本任务仍有请求正在完成")
		}
	}
	known := map[string]bool{}
	for _, m := range t.members {
		known[m.UID] = true
	}
	for _, uid := range uids {
		if !known[uid] {
			return errors.New("UID 不在本轮入会清单中")
		}
	}
	targets := t.offlineTargets(uids)
	if retry {
		if t.OfflineState != "partial" {
			return errors.New("本轮没有可重试的下线失败记录")
		}
		for key := range targets {
			if !t.offlineFailures[key] {
				delete(targets, key)
			}
		}
	}
	if len(targets) == 0 || len(targets) != count {
		return errors.New("可下线人数已变化或缺少原上线凭据，请重新核对")
	}
	t.OfflineTotal = len(targets)
	t.OfflineOK = 0
	t.OfflineFailed = 0
	t.OfflineState = "queued"
	t.offlineTargetsPending = targets
	t.offlineFailures = map[string]bool{}
	t.offlineAttempt++
	s.queue = append(s.queue, id)
	return nil
}

func (s *Service) offlineCommand(w http.ResponseWriter, body []byte) bool {
	if len(body) > 2048 {
		return false
	}
	var input struct {
		Type   string
		TaskID string
		UIDs   []string
		Count  int
		Retry  bool
	}
	if json.Unmarshal(body, &input) != nil || input.Type != "meeting.offline" {
		return false
	}
	if !taskID.MatchString(input.TaskID) {
		send(w, 400, obj{"error": "无效任务 ID"})
		return true
	}
	if err := s.startOffline(input.TaskID, input.UIDs, input.Count, input.Retry); err != nil {
		send(w, 409, obj{"error": err.Error()})
		return true
	}
	send(w, 202, obj{"queued": true, "count": input.Count})
	return true
}

func (s *Service) finishOffline(j *activeJob, m Member, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[j.id]
	delete(s.busyMembers, admissionKey(j.client, m))
	j.live--
	if err != nil {
		t.OfflineFailed++
		t.offlineFailures[memberKey(m)] = true
	} else {
		t.OfflineOK++
	}
}
