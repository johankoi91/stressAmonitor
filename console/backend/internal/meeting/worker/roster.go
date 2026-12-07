package worker

import (
	"errors"
	"net/http"
	"sort"
)

type rosterMember struct {
	UID        string `json:"uid"`
	NodeID     string `json:"nodeId"`
	Publishing bool   `json:"publishing"`
}
type rosterRoom struct {
	Index   int            `json:"index"`
	Members []rosterMember `json:"members"`
	Room    string         `json:"room"`
	UIDs    []string       `json:"uids"`
}

// members is the immutable notification snapshot; retries only update progress.
func (s *Service) roster(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	task := s.tasks[r.PathValue("id")]
	if task == nil {
		s.mu.Unlock()
		send(w, http.StatusNotFound, obj{"error": "任务不存在或已随服务重启清空"})
		return
	}
	members := task.members
	if r.URL.Query().Get("scope") == "receipt" {
		members = task.allMembers
	}
	s.mu.Unlock()
	send(w, http.StatusOK, obj{"rooms": groupRooms(members)})
}

func groupRooms(members []Member) []rosterRoom {
	indexes := map[string]int{}
	rooms := []rosterRoom{}
	for _, member := range members {
		i, exists := indexes[member.Room]
		if !exists {
			i = len(rooms)
			indexes[member.Room] = i
			rooms = append(rooms, rosterRoom{Room: member.Room, Index: member.ChannelIndex})
		}
		rooms[i].Members = append(rooms[i].Members, rosterMember{member.UID, member.NodeID, member.Audio == 1})
		rooms[i].UIDs = append(rooms[i].UIDs, member.UID)
	}
	sort.SliceStable(rooms, func(i, j int) bool { return rooms[i].Index < rooms[j].Index })
	return rooms
}

type RoomRange struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Array positions refer to the same stable ordering returned by the receipt API.
func (t *taskData) chooseRooms(selection *RoomRange) error {
	if selection == nil {
		return nil
	}
	rooms := groupRooms(t.allMembers)
	if selection.From < 0 || selection.To < selection.From || selection.To >= len(rooms) {
		return errors.New("会议范围超出原始清单，下标从 0 开始且包含两端")
	}
	selected := rooms[selection.From : selection.To+1]
	ids := make(map[string]bool, len(selected))
	for _, room := range selected {
		ids[room.Room] = true
	}
	members := make([]Member, 0)
	for _, m := range t.allMembers {
		if ids[m.Room] {
			members = append(members, m)
		}
	}
	t.members = members
	t.Rooms = len(selected)
	t.Total = len(members)
	r := *selection
	t.Selection = &r
	return nil
}
