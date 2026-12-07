package control

import (
	"context"
	"log"
	"sort"
	"strconv"
	"time"

	"rtcstress/internal/wire"
)

// SetSettings retains the latest snapshot for newly connected/reconnected nodes.
func (h *Hub) SetSettings(snapshot wire.SettingsSnapshot) {
	h.settingsMu.Lock()
	h.settings = &snapshot
	h.settingsMu.Unlock()
}

func (h *Hub) SyncSettings(ctx context.Context, snapshot wire.SettingsSnapshot) wire.SettingsSync {
	type delivery struct {
		node, id string
		peer     *wire.Peer
		result   chan wire.Frame
		err      error
	}
	report := wire.SettingsSync{Version: snapshot.Version, Applied: []string{}, Failed: map[string]string{}}
	h.settingsMu.Lock()
	h.settings = &snapshot
	h.mu.Lock()
	var deliveries []*delivery
	for node, link := range h.nodes {
		if !link.state.Online || link.peer == nil {
			continue
		}
		id := "settings-" + strconv.FormatUint(h.ids.Add(1), 10)
		item := &delivery{node: node, id: id, peer: link.peer, result: make(chan wire.Frame, 1)}
		h.pending[id] = rpcWait{node: node, result: item.result}
		deliveries = append(deliveries, item)
	}
	h.mu.Unlock()
	// Serialize sends with reconnect snapshots so a stale snapshot cannot be
	// delivered after a newer save. Acknowledgements are read after unlocking.
	for _, item := range deliveries {
		item.err = item.peer.Send(wire.Frame{Type: "settings", RequestID: item.id, Settings: &snapshot})
	}
	h.settingsMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for _, item := range deliveries {
		if item.err != nil {
			report.Failed[item.node] = "配置发送失败"
		} else {
			var frame wire.Frame
			received := false
			// Other nodes may already have acknowledged while one node timed
			// out. Always consume a queued acknowledgement before cancellation.
			select {
			case frame = <-item.result:
				received = true
			default:
				select {
				case frame = <-item.result:
					received = true
				case <-ctx.Done():
				}
			}
			if received {
				if frame.Error != "" {
					report.Failed[item.node] = frame.Error
				} else if frame.ConfigVersion != snapshot.Version {
					report.Failed[item.node] = "节点确认的配置版本不一致"
				} else {
					report.Applied = append(report.Applied, item.node)
				}
			} else {
				report.Failed[item.node] = "等待节点确认配置超时，可重新保存重试"
			}
		}
		h.mu.Lock()
		delete(h.pending, item.id)
		h.mu.Unlock()
		log.Printf("节点 %s 配置同步结果，版本=%.64q requestId=%s 错误=%.256q", item.node, snapshot.Version, item.id, report.Failed[item.node])
	}
	sort.Strings(report.Applied)
	return report
}

func (t *ClusterTransport) SetSettings(snapshot wire.SettingsSnapshot) {
	t.Hub.SetSettings(snapshot)
}

func (t *ClusterTransport) SyncSettings(ctx context.Context, snapshot wire.SettingsSnapshot) wire.SettingsSync {
	report := t.Hub.SyncSettings(ctx, snapshot)
	report.Applied = append([]string{"A"}, report.Applied...)
	return report
}

// Save persists first, then waits for online nodes to confirm durable receipt.
// Failed delivery is reported separately from successful persistence.
func (m *Manager) Save(ctx context.Context, settings Settings) (wire.SettingsSync, error) {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	if err := m.Update(settings); err != nil {
		return wire.SettingsSync{}, err
	}
	m.mu.Lock()
	snapshot := wire.NewSettingsSnapshot(m.settings.Config, m.settings.Hosts)
	m.mu.Unlock()
	if transport, ok := m.transport.(interface {
		SyncSettings(context.Context, wire.SettingsSnapshot) wire.SettingsSync
	}); ok {
		return transport.SyncSettings(ctx, snapshot), nil
	}
	return wire.SettingsSync{Version: snapshot.Version, Applied: []string{"A"}}, nil
}
