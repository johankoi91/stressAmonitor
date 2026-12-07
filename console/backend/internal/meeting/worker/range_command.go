package worker

import (
	"encoding/json"
	"net/http"
)

// Small operator commands share the JSON event ingress. RTC notifications still
// require their webhook credential; these commands only act on a known local job.
func (s *Service) handleRangeCommand(w http.ResponseWriter, body []byte) bool {
	var cmd struct {
		Type   string `json:"type"`
		Task   string `json:"taskId"`
		Action string `json:"action"`
		From   *int   `json:"from"`
		To     *int   `json:"to"`
	}
	if len(body) > 1024 || json.Unmarshal(body, &cmd) != nil || cmd.Type != "meeting.join-range" {
		return false
	}
	if !taskID.MatchString(cmd.Task) || cmd.From == nil || cmd.To == nil {
		send(w, 400, obj{"error": "需要任务 ID 和完整会议范围"})
		return true
	}
	selection := &RoomRange{*cmd.From, *cmd.To}
	switch cmd.Action {
	case "start":
		if err := s.startRange(cmd.Task, selection); err != nil {
			send(w, 409, obj{"error": err.Error()})
			return true
		}
		send(w, 202, obj{"started": true})
	case "retest":
		run, err := s.retestRange(cmd.Task, selection)
		if err != nil {
			send(w, 409, obj{"error": err.Error()})
			return true
		}
		send(w, 202, run)
	default:
		send(w, 400, obj{"error": "未知入会操作"})
	}
	return true
}
