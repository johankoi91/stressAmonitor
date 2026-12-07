package worker

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"
)

type requestRecord struct {
	exchange *exchangeDetail
	Seq      int       `json:"seq"`
	Attempt  int       `json:"attempt"`
	Room     string    `json:"room"`
	UID      string    `json:"uid"`
	Step     string    `json:"step"`
	Method   string    `json:"method"`
	Path     string    `json:"path"`
	Started  time.Time `json:"started"`
	Duration int64     `json:"durationMs"`
	State    string    `json:"state"`
	Status   int       `json:"httpStatus,omitempty"`
	Code     *int      `json:"code,omitempty"`
	Trace    string    `json:"traceId,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}
type recorderKey struct{}
type recorder struct {
	service *Service
	id      string
	attempt int
	member  Member
}

func withRecorder(ctx context.Context, s *Service, j *activeJob, m Member) context.Context {
	return context.WithValue(ctx, recorderKey{}, recorder{s, j.id, j.attempt, m})
}
func beginRequest(ctx context.Context, step, method, path string, request bodyPreview) func(int, *int, string, error, bodyPreview, string) {
	scope, ok := ctx.Value(recorderKey{}).(recorder)
	if !ok {
		return func(int, *int, string, error, bodyPreview, string) {}
	}
	s := scope.service
	s.mu.Lock()
	t := s.tasks[scope.id]
	i := len(t.history)
	started := time.Now()
	exchange := &exchangeDetail{Request: request}
	s.previews.keep(&exchange.Request)
	t.history = append(t.history, requestRecord{exchange: exchange, Seq: i + 1, Attempt: scope.attempt, Room: scope.member.Room, UID: scope.member.UID, Step: step, Method: method, Path: path, Started: started.UTC(), State: "running"})
	s.mu.Unlock()
	return func(status int, code *int, trace string, err error, response bodyPreview, failure string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		row := &t.history[i]
		row.Duration = time.Since(started).Milliseconds()
		row.Status = status
		row.Code = code
		row.Trace = trace
		exchange.Response = response
		s.previews.keep(&exchange.Response)
		exchange.Error = failure
		row.State = "ok"
		if err == nil {
			return
		}
		row.State = "failed"
		var network net.Error
		switch {
		case errors.Is(err, context.Canceled):
			row.Detail = "请求已取消"
		case errors.As(err, &network) && network.Timeout():
			row.Detail = "连接或响应超时"
		case status == 0:
			row.Detail = "网络请求失败，未收到 HTTP 响应"
		case code != nil && *code != 0:
			row.Detail = "会议服务返回业务错误"
		case status/100 != 2:
			row.Detail = "会议服务返回 HTTP 错误"
		default:
			row.Detail = "响应读取或解析失败"
		}
	}
}

func (s *Service) requestPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("view") == "offline" {
		s.offlinePreview(w, r)
		return
	}
	if q.Get("view") == "roster" {
		s.roster(w, r)
		return
	}
	if q.Has("seq") {
		seq, err := strconv.Atoi(q.Get("seq"))
		if err != nil || seq < 1 {
			send(w, 400, obj{"error": "请求序号无效"})
			return
		}
		s.mu.Lock()
		task := s.tasks[r.PathValue("id")]
		if task == nil || seq > len(task.history) {
			s.mu.Unlock()
			send(w, 404, obj{"error": "请求记录不存在"})
			return
		}
		record := task.history[seq-1]
		detail := *record.exchange
		s.mu.Unlock()
		send(w, 200, obj{"record": record, "exchange": detail})
		return
	}
	offset, err := strconv.Atoi(q.Get("offset"))
	if q.Get("offset") == "" {
		offset = 0
		err = nil
	}
	if err != nil || offset < 0 {
		send(w, 400, obj{"error": "offset 无效"})
		return
	}
	limit := 50
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			send(w, 400, obj{"error": "limit 须为 1 到 200"})
			return
		}
	}
	room, uid, state := q.Get("room"), q.Get("uid"), q.Get("state")
	s.mu.Lock()
	t := s.tasks[r.PathValue("id")]
	if t == nil {
		s.mu.Unlock()
		send(w, 404, obj{"error": "任务不存在或已随服务重启清空"})
		return
	}
	total := 0
	list := make([]requestRecord, 0, limit)
	for _, row := range t.history {
		if room != "" && room != row.Room || uid != "" && uid != row.UID || state != "" && state != row.State {
			continue
		}
		if total >= offset && len(list) < limit {
			list = append(list, row)
		}
		total++
	}
	s.mu.Unlock()
	send(w, 200, obj{"total": total, "items": list})
}
