package control

import (
	"log"
	"sort"
	"time"

	"rtcstress/internal/worker"
)

type ConnectionIssue struct {
	worker.SDKIssue
	Node    string    `json:"node"`
	Address string    `json:"address,omitempty"`
	Process string    `json:"process"`
	PID     int       `json:"pid,omitempty"`
	Channel string    `json:"channel"`
	UID     uint64    `json:"uid"`
	At      time.Time `json:"at"`
}

func (r *runState) recordIssue(key string, e worker.Event, printLog bool) {
	old, exists := r.connectionIssues[key]
	// A delayed SDK callback is more specific than a timeout inferred by the center.
	if r.connectionIssues == nil {
		r.connectionIssues = map[string]ConnectionIssue{}
	}
	row := ConnectionIssue{SDKIssue: *e.Issue, Node: e.Host, Process: e.Process, PID: r.processes[e.Process].PID, Channel: e.Channel, UID: e.UID, At: e.At}
	if e.PID != 0 {
		row.PID = e.PID
	}
	for _, hp := range r.task.Plan.Hosts {
		if hp.Host == e.Host {
			row.Node, row.Address = hp.TargetNode(), hp.NodeAddress
			break
		}
	}
	if r.report != nil {
		r.report.evidence.incident(row)
	}
	if exists && old.Kind != "timeout" && !e.At.After(old.At) {
		return
	}
	r.connectionIssues[key] = row
	if printLog {
		e.PID = row.PID
		e.LogSDKIssue(r.task.ID, row.Node, row.Address)
	}
}

// Only connections that reached Connect and have not acknowledged joining are pending.
func (r *runState) joinTimeout(host, process string, at time.Time) {
	count := 0
	for key, e := range r.pendingJoins {
		if e.Host != host || (process != "" && e.Process != process) {
			continue
		}
		detail := *e.Issue
		detail.Kind, detail.Since = "timeout", e.At
		e.Issue, e.At = &detail, at
		r.recordIssue(key, e, count < 10)
		delete(r.pendingJoins, key)
		count++
	}
	if count > 0 {
		log.Printf("SDK 入频道超时 taskId=%s 执行组=%s 未确认连接=%d，详情见任务总览", r.task.ID, host, count)
	}
}

func (r *runState) issueRows() []ConnectionIssue {
	rows := make([]ConnectionIssue, 0, len(r.connectionIssues))
	for _, v := range r.connectionIssues {
		rows = append(rows, v)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if !a.At.Equal(b.At) {
			return a.At.After(b.At)
		}
		if a.Process != b.Process {
			return a.Process < b.Process
		}
		return a.Connection < b.Connection
	})
	return rows
}
