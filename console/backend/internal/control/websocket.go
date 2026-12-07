package control

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"rtcstress/internal/monitor"
	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
	"sort"
)

type NodeState struct {
	ClockOffsetMS     float64    `json:"clockOffsetMs,omitempty"`
	ClockRTTMS        float64    `json:"clockRttMs,omitempty"`
	ClockCheckedAt    *time.Time `json:"clockCheckedAt,omitempty"`
	AudioVersion      string     `json:"audioVersion,omitempty"`
	AudioCount        int        `json:"audioCount"`
	AudioError        string     `json:"audioError,omitempty"`
	ConfigVersion     string     `json:"configVersion,omitempty"`
	ConfigError       string     `json:"configError,omitempty"`
	ID                string     `json:"id"`
	Name              string     `json:"name,omitempty"`
	Online            bool       `json:"online"`
	Mode              string     `json:"mode"`
	Version           string     `json:"version"`
	BootID            string     `json:"bootId,omitempty"`
	ConnectedAt       *time.Time `json:"connectedAt,omitempty"`
	LastSeenAt        *time.Time `json:"lastSeenAt,omitempty"`
	ActiveTaskID      string     `json:"activeTaskId,omitempty"`
	Reconnects        int        `json:"reconnects"`
	LastError         string     `json:"lastError,omitempty"`
	AddressConfigured bool       `json:"addressConfigured,omitempty"`
	Address           string     `json:"address"`
	WorkDir           string     `json:"workDir"`
}
type nodeLink struct {
	audioTarget string
	state       NodeState
	peer        *wire.Peer
	generation  uint64
}
type rpcWait struct {
	node   string
	result chan wire.Frame
}
type Hub struct {
	Processes        monitor.ProcessHistory
	localAddress     string
	registrationPath string
	audioAssets      []worker.AudioAsset
	audioVersion     string
	settingsMu       sync.Mutex
	settings         *wire.SettingsSnapshot
	Telemetry        *monitor.Store
	mu               sync.Mutex
	nodes            map[string]*nodeLink
	sessions         map[string]*remoteSession
	pending          map[string]rpcWait
	ids              atomic.Uint64
	grace            time.Duration
	closed           bool
}

func NewHub(knownNodes []string, grace time.Duration) *Hub {
	if grace <= 0 {
		grace = 45 * time.Second
	}
	nodes := map[string]*nodeLink{}
	for _, id := range knownNodes {
		if scenario.ValidID(id) && id != "A" {
			nodes[id] = &nodeLink{state: NodeState{ID: id, Mode: "websocket"}}
		}
	}
	return &Hub{Telemetry: monitor.NewStore(), nodes: nodes, sessions: map[string]*remoteSession{}, pending: map[string]rpcWait{}, grace: grace}
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	node := r.URL.Query().Get("node")
	if !scenario.ValidID(node) || node == "A" {
		log.Printf("拒绝节点登记，来源=%s node=%.64q，节点标识无效或为中心保留的 A", r.RemoteAddr, node)
		http.Error(w, "节点标识无效，A 保留给中心", http.StatusBadRequest)
		return
	}
	upgrade := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == "" }, HandshakeTimeout: 10 * time.Second}
	conn, err := upgrade.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("节点 %s WebSocket 握手失败，来源=%s: %v", node, r.RemoteAddr, err)
		return
	}
	peer := &wire.Peer{Conn: conn}
	defer conn.Close()
	conn.SetReadLimit(8 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var hello wire.Frame
	if err := conn.ReadJSON(&hello); err != nil {
		log.Printf("节点 %s 读取登记消息失败，来源=%s: %v", node, r.RemoteAddr, err)
		return
	}
	if hello.Type != "hello" || hello.Node != node || hello.BootID == "" {
		log.Printf("节点 %s 登记消息无效，来源=%s type=%.64q node=%.64q bootId为空=%t", node, r.RemoteAddr, hello.Type, hello.Node, hello.BootID == "")
		return
	}
	reported := strings.TrimSpace(hello.Address)
	if reported != "" && !scenario.ValidHostAddress(reported) {
		log.Printf("节点 %s 登记失败，来源=%s，上报的 NODE_ADDRESS 格式无效", node, r.RemoteAddr)
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "invalid node address"), time.Now().Add(time.Second))
		return
	}
	now := time.Now().UTC()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	link := h.nodes[node]
	if link == nil {
		link = &nodeLink{state: NodeState{ID: node, Mode: "websocket"}}
	}
	if err := h.saveReportedAddressLocked(node, link.state, reported, hello.WorkDir); err != nil {
		h.mu.Unlock()
		log.Printf("保存节点 %s 的管理地址失败: %v", node, err)
		return
	}
	h.nodes[node] = link
	old := link.peer
	oldBootID, oldAddress := link.state.BootID, link.state.Address
	if link.state.BootID != "" {
		link.state.Reconnects++
	}
	link.generation++
	generation := link.generation
	link.peer = peer
	link.state.Online = true
	link.state.Version = hello.Version
	link.state.AddressConfigured = reported != ""
	link.state.Address = reported
	if !link.state.AddressConfigured {
		link.state.Address, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	link.state.WorkDir = hello.WorkDir
	link.state.BootID = hello.BootID
	link.state.ConnectedAt = &now
	link.state.LastSeenAt = &now
	link.state.LastError = ""
	session := h.sessions[node]
	reconnects := link.state.Reconnects
	h.mu.Unlock()
	if old != nil {
		if oldBootID != hello.BootID {
			log.Printf("节点 %s 疑似 NODE_ID 重复，新实例已替换在线连接。旧来源=%s 旧地址=%q 旧bootId=%.64q 新来源=%s 新上报地址=%q 新bootId=%.64q",
				node, old.Conn.RemoteAddr(), oldAddress, oldBootID, r.RemoteAddr, reported, hello.BootID)
			reason := "另一 Agent 实例已使用同一 NODE_ID，请检查节点编号是否重复"
			_ = old.Conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, reason), time.Now().Add(time.Second))
		}
		_ = old.Conn.Close()
	}
	stage := "发送登记确认"
	defer func() { h.disconnected(node, peer, generation, stage, err) }()
	if err = peer.Send(wire.Frame{Type: "welcome", Node: node}); err != nil {
		return
	}
	log.Printf("节点 %s 已上线，来源=%s 上报地址=%q bootId=%.64q 协议版本=%.64q 重连次数=%d", node, r.RemoteAddr, reported, hello.BootID, hello.Version, reconnects)
	h.settingsMu.Lock()
	if h.settings != nil {
		stage = "推送配置"
		err = peer.Send(wire.Frame{Type: "settings", Settings: h.settings})
	}
	if err == nil && h.audioVersion != "" {
		stage = "推送素材清单"
		h.mu.Lock()
		link.audioTarget = h.audioVersion
		h.mu.Unlock()
		err = peer.Send(wire.Frame{Type: "audio_library", AudioAssets: h.audioAssets, AudioVersion: h.audioVersion})
	}
	h.settingsMu.Unlock()
	if err != nil {
		return
	}
	if session != nil && session.bootID != hello.BootID {
		session.finish(errors.New("节点 " + node + " 已重启，原任务无法继续"))
	}
	h.handle(node, peer, wire.Frame{Type: "snapshot", Snapshot: hello.Snapshot})
	if hello.Telemetry != nil {
		h.handle(node, peer, wire.Frame{Type: "telemetry", Telemetry: hello.Telemetry})
	}
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(30 * time.Second)) })
	done := make(chan struct{})
	pingFailed := make(chan error, 1)
	defer close(done)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if pingErr := peer.Ping(); pingErr != nil {
					pingFailed <- pingErr
					_ = conn.Close()
					return
				}
			}
		}
	}()
	stage = "读取节点消息"
	for {
		var frame wire.Frame
		if err = conn.ReadJSON(&frame); err != nil {
			select {
			case err = <-pingFailed:
				stage = "发送 WebSocket 心跳"
			default:
			}
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		h.handle(node, peer, frame)
	}
}

func (h *Hub) handle(node string, peer *wire.Peer, frame wire.Frame) {
	h.mu.Lock()
	link := h.nodes[node]
	if link == nil || link.peer != peer {
		h.mu.Unlock()
		return
	}
	now := time.Now().UTC()
	link.state.LastSeenAt = &now
	if frame.Type == "heartbeat" {
		link.state.ActiveTaskID = frame.TaskID
	}
	session := h.sessions[node]
	if frame.Type == "result" {
		if frame.AudioVersion != "" && (link.audioTarget == "" || frame.AudioVersion == link.audioTarget) {
			link.state.AudioError = frame.Error
			if frame.Error == "" {
				link.state.AudioVersion = frame.AudioVersion
				link.state.AudioCount = frame.AudioCount
			}
		}
		if frame.ConfigVersion != "" {
			link.state.ConfigError = frame.Error
			if frame.Error == "" {
				link.state.ConfigVersion = frame.ConfigVersion
			}
		}
		wait, ok := h.pending[frame.RequestID]
		if ok && wait.node == node {
			delete(h.pending, frame.RequestID)
			select {
			case wait.result <- frame:
			default:
			}
		}
		h.mu.Unlock()
		if frame.RequestID == "" {
			if frame.ConfigVersion != "" {
				log.Printf("节点 %s 配置同步回执，版本=%.64q 错误=%.256q", node, frame.ConfigVersion, frame.Error)
			}
			if frame.AudioVersion != "" {
				log.Printf("节点 %s 素材同步回执，版本=%.64q 数量=%d 错误=%.256q", node, frame.AudioVersion, frame.AudioCount, frame.Error)
			}
		}
		return
	}
	if frame.Type == "snapshot" && frame.Snapshot != nil {
		if frame.Snapshot.Finished {
			link.state.ActiveTaskID = ""
		} else {
			link.state.ActiveTaskID = frame.Snapshot.TaskID
		}
	}
	if frame.Type == "finished" && session != nil && session.taskID == frame.TaskID {
		link.state.ActiveTaskID = ""
	}
	h.mu.Unlock()
	switch frame.Type {
	case worker.AudioSnapshot:
		if session != nil && session.taskID == frame.TaskID && frame.Event != nil && frame.Event.Type == worker.AudioSnapshot {
			event := *frame.Event
			event.Host = session.request.Plan.Host
			session.receive(event)
		}
	case "process_cpu":
		if frame.Processes != nil {
			h.Processes.Add(node, *frame.Processes)
		}
	case "telemetry":
		if frame.Telemetry != nil {
			h.Telemetry.Add(node, *frame.Telemetry)
		}
	case "snapshot":
		if frame.Snapshot == nil {
			return
		}
		snapshot := frame.Snapshot
		if session == nil {
			if snapshot.TaskID != "" && !snapshot.Finished {
				_ = peer.Send(wire.Frame{Type: "stop", TaskID: snapshot.TaskID})
			}
			return
		}
		if snapshot.TaskID == session.taskID {
			session.snapshot(*snapshot)
			if !snapshot.Finished && session.isStopping() {
				_ = peer.Send(wire.Frame{Type: "stop", TaskID: session.taskID})
			}
		} else if session.isStopping() {
			if snapshot.TaskID == "" || snapshot.Finished {
				session.finish(nil)
			} else {
				session.finish(errors.New("节点已有其他任务，无法确认原任务退出"))
			}
		} else {
			_ = peer.Send(wire.Frame{Type: "dispatch", TaskID: session.taskID, Request: &session.request})
		}
	case "event":
		if session != nil && frame.TaskID == session.taskID && frame.Event != nil {
			session.event(frame.Sequence, *frame.Event)
		}
	case "finished":
		if session != nil && frame.TaskID == session.taskID {
			var err error
			if frame.Error != "" {
				err = errors.New(frame.Error)
			}
			session.finish(err)
		}
	}
}

func (h *Hub) disconnected(node string, peer *wire.Peer, generation uint64, stage string, err error) {
	h.mu.Lock()
	link := h.nodes[node]
	if link == nil || link.peer != peer {
		h.mu.Unlock()
		return
	}
	link.peer = nil
	link.state.Online = false
	link.state.LastError = "连接中断，等待节点重连"
	session := h.sessions[node]
	state := link.state
	if h.closed {
		stage = "中心关闭"
	}
	h.mu.Unlock()
	log.Printf("节点 %s 已离线，来源=%s bootId=%.64q 在线时长=%s 最后收到消息=%s taskId=%.80q 阶段=%s 原因=%.256q",
		node, peer.Conn.RemoteAddr(), state.BootID, time.Since(*state.ConnectedAt).Round(time.Millisecond), state.LastSeenAt.Format(time.RFC3339), state.ActiveTaskID, stage, err)
	if session != nil {
		session.receive(worker.Event{Type: "node_offline", Host: session.request.Plan.Host, At: time.Now().UTC(), Message: "WebSocket 已断开，等待重连同步"})
	}
	time.AfterFunc(h.grace, func() {
		h.mu.Lock()
		expired := h.nodes[node] == link && link.peer == nil && link.generation == generation
		active := h.sessions[node]
		h.mu.Unlock()
		if expired && active != nil {
			active.finish(fmt.Errorf("节点 %s 超过 %s 未重连", node, h.grace))
		}
	})
}

func (h *Hub) Ready(node string) bool {
	if node == "A" {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.nodes[node] != nil && h.nodes[node].state.Online
}
func (h *Hub) Nodes() []NodeState {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []NodeState{{
		ID: "A", Online: true, Mode: "local", Version: wire.Version,
		Address: h.localAddress, AddressConfigured: h.localAddress != "",
	}}
	ids := make([]string, 0, len(h.nodes))
	for id := range h.nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		out = append(out, h.nodes[id].state)
	}
	return out
}
func (h *Hub) send(node string, frame wire.Frame) error {
	h.mu.Lock()
	link := h.nodes[node]
	var peer *wire.Peer
	if link != nil {
		peer = link.peer
	}
	h.mu.Unlock()
	if peer == nil {
		return fmt.Errorf("节点 %s 未连接到中心", node)
	}
	return peer.Send(frame)
}

func (h *Hub) Check(ctx context.Context, node string, req worker.Request) (err error) {
	id := "check-" + strconv.FormatUint(h.ids.Add(1), 10)
	started := time.Now()
	defer func() {
		if err != nil {
			log.Printf("节点 %s 任务预检失败，taskId=%.80q requestId=%s 耗时=%s 原因=%.256q", node, req.TaskID, id, time.Since(started).Round(time.Millisecond), taskLogError(err, req.Config.Token))
		}
	}()
	response := make(chan wire.Frame, 1)
	h.mu.Lock()
	h.pending[id] = rpcWait{node, response}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.pending, id); h.mu.Unlock() }()
	if err := h.send(node, wire.Frame{Type: "check", RequestID: id, Request: &req}); err != nil {
		return err
	}
	timeout := 25 * time.Second
	if len(req.Assets) > 0 {
		timeout = 180 * time.Second
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case frame := <-response:
		if frame.Error != "" {
			return errors.New(node + ": " + frame.Error)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return fmt.Errorf("节点 %s 环境检查超时", node)
	}
}

func (h *Hub) Start(node string, req worker.Request, receive func(worker.Event)) (wire.TaskSession, error) {
	h.mu.Lock()
	link := h.nodes[node]
	if link == nil || link.peer == nil || !link.state.Online {
		h.mu.Unlock()
		return nil, fmt.Errorf("节点 %s 不在线", node)
	}
	if h.sessions[node] != nil || link.state.ActiveTaskID != "" {
		h.mu.Unlock()
		return nil, fmt.Errorf("节点 %s 已有任务", node)
	}
	s := &remoteSession{hub: h, node: node, taskID: req.TaskID, bootID: link.state.BootID, request: req, receive: receive, done: make(chan error, 1)}
	h.sessions[node] = s
	link.state.ActiveTaskID = req.TaskID
	h.mu.Unlock()
	if err := h.send(node, wire.Frame{Type: "dispatch", TaskID: req.TaskID, Request: &req}); err != nil {
		s.finish(err)
		return nil, err
	}
	log.Printf("节点 %s 任务已下发，taskId=%.80q bootId=%.64q 计划进程数=%d", node, req.TaskID, s.bootID, len(req.Plan.Processes))
	return s, nil
}

func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	peers := []*wire.Peer{}
	for _, link := range h.nodes {
		if link.peer != nil {
			peers = append(peers, link.peer)
		}
	}
	h.mu.Unlock()
	for _, peer := range peers {
		_ = peer.Conn.Close()
	}
}

type remoteSession struct {
	hub                  *Hub
	node, taskID, bootID string
	request              worker.Request
	receive              func(worker.Event)
	mu                   sync.Mutex
	sequence             uint64
	done                 chan error
	once                 sync.Once
	result               error
	stopping             bool
}

func (s *remoteSession) Done() <-chan error { return s.done }
func (s *remoteSession) Send(command worker.Command) error {
	return s.hub.send(s.node, wire.Frame{Type: "command", TaskID: s.taskID, Command: &command})
}
func (s *remoteSession) Stop() error {
	s.mu.Lock()
	s.stopping = true
	s.mu.Unlock()
	select {
	case <-s.done:
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.result
	default:
	}
	timeout := time.NewTimer(s.hub.grace + 5*time.Second)
	defer timeout.Stop()
	retry := time.NewTicker(time.Second)
	defer retry.Stop()
	_ = s.hub.send(s.node, wire.Frame{Type: "stop", TaskID: s.taskID})
	for {
		select {
		case <-s.done:
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.result
		case <-retry.C:
			_ = s.hub.send(s.node, wire.Frame{Type: "stop", TaskID: s.taskID})
		case <-timeout.C:
			err := fmt.Errorf("节点 %s 未确认任务退出", s.node)
			s.finish(err)
			return err
		}
	}
}
func (s *remoteSession) isStopping() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.stopping }
func (s *remoteSession) finish(err error) {
	s.once.Do(func() {
		if err != nil {
			log.Printf("节点 %s 任务失败，taskId=%.80q 原因=%.256q", s.node, s.taskID, taskLogError(err, s.request.Config.Token))
		} else {
			log.Printf("节点 %s 任务已结束，taskId=%.80q", s.node, s.taskID)
		}
		s.mu.Lock()
		s.result = err
		s.mu.Unlock()
		s.hub.mu.Lock()
		if s.hub.sessions[s.node] == s {
			delete(s.hub.sessions, s.node)
		}
		s.hub.mu.Unlock()
		s.done <- err
		close(s.done)
	})
}

func taskLogError(err error, token string) string {
	if token != "" {
		return strings.ReplaceAll(err.Error(), token, "[已隐藏]")
	}
	return err.Error()
}
func (s *remoteSession) event(sequence uint64, e worker.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sequence <= s.sequence {
		return
	}
	s.sequence = sequence
	e.Host = s.request.Plan.Host
	s.receive(e)
}
func (s *remoteSession) snapshot(snapshot wire.Snapshot) {
	s.mu.Lock()
	if snapshot.Sequence < s.sequence {
		s.mu.Unlock()
		return
	}
	s.sequence = snapshot.Sequence
	for i := range snapshot.Events {
		snapshot.Events[i].Host = s.request.Plan.Host
	}
	s.receive(worker.Event{Type: "snapshot", Host: s.request.Plan.Host, At: time.Now().UTC(), Snapshot: snapshot.Events})
	s.mu.Unlock()
	if snapshot.Finished {
		var err error
		if snapshot.Error != "" {
			err = errors.New(snapshot.Error)
		}
		s.finish(err)
	}
}
