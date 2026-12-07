package control

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
)

type audioWait struct {
	host string
	q    worker.AudioQuery
	done chan *worker.AudioSample
}

func (h *HTTP) audioSnapshot(w http.ResponseWriter, r *http.Request) {
	var target struct {
		Channel   string `json:"channel"`
		UID       uint64 `json:"uid"`
		RemoteUID uint64 `json:"remoteUid"`
	}
	if !decode(w, r, &target) {
		return
	}
	if target.Channel == "" || target.UID == 0 || target.UID == target.RemoteUID {
		reply(w, 400, map[string]string{"error": "请选择频道和不同的本地、远端 UID"})
		return
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		reply(w, 500, map[string]string{"error": "生成查询编号失败"})
		return
	}
	q := worker.AudioQuery{ID: hex.EncodeToString(nonce[:]), Channel: target.Channel, UID: target.UID, RemoteUID: target.RemoteUID}
	sample, err := h.Manager.sampleAudio(r.Context(), r.PathValue("id"), q)
	if err != nil {
		reply(w, 409, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, 200, sample)
}

func (m *Manager) sampleAudio(ctx context.Context, id string, q worker.AudioQuery) (*worker.AudioSample, error) {
	m.mu.Lock()
	run := m.tasks[id]
	if run == nil || run.task.State != "running" || run.task.Config.Engine != "go-sdk" {
		m.mu.Unlock()
		return nil, errors.New("音频诊断需要运行中的 Go SDK 任务")
	}
	var session wire.TaskSession
	var host string
	peerFound := q.RemoteUID == 0
	for _, h := range run.task.Plan.Hosts {
		for _, p := range h.Processes {
			for _, c := range p.Connections {
				if c.Channel != q.Channel {
					continue
				}
				if c.UID == q.UID {
					host = h.Host
					q.Process = p.ID
					session = run.sessions[host]
				}
				if c.UID == q.RemoteUID && c.AudioSource >= 0 {
					peerFound = true
				}
			}
		}
	}
	if session == nil || !peerFound {
		m.mu.Unlock()
		return nil, errors.New("连接或所选发送者不在当前任务频道中")
	}
	if run.audioQueries == nil {
		run.audioQueries = make(map[string]audioWait)
	}
	if _, busy := run.audioQueries[q.Process]; busy {
		m.mu.Unlock()
		return nil, errors.New("该进程正在采样，请稍后重试")
	}
	result := make(chan *worker.AudioSample, 1)
	run.audioQueries[q.Process] = audioWait{host: host, q: q, done: result}
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(run.audioQueries, q.Process); m.mu.Unlock() }()
	if err := session.Send(worker.Command{Type: worker.AudioSnapshot, Query: &q}); err != nil {
		return nil, err
	}
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
	select {
	case s := <-result:
		if s.Error != "" {
			return nil, errors.New(s.Error)
		}
		return s, nil
	case <-ctx.Done():
		_ = session.Send(worker.Command{Type: worker.CancelAudioSnapshot, Query: &q})
		return nil, ctx.Err()
	case <-run.ctx.Done():
		return nil, errors.New("压测任务已结束")
	case <-timer.C:
		return nil, errors.New("节点未在时限内返回快照，请检查连接和节点版本")
	}
}
