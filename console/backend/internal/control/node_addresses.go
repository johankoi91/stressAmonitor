package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
)

// OpenHub restores the addresses reported by agents so offline nodes still
// show their configured address after a center restart.
func OpenHub(path string, grace time.Duration, localAddress string) (*Hub, error) {
	localAddress = strings.TrimSpace(localAddress)
	if localAddress != "" && !scenario.ValidHostAddress(localAddress) {
		return nil, errors.New("NODE_ADDRESS 须为 IP 地址或主机名")
	}
	h := NewHub(nil, grace)
	h.localAddress = localAddress
	h.registrationPath = path
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	var hosts []scenario.Host
	if err := json.Unmarshal(data, &hosts); err != nil {
		return nil, err
	}
	for _, host := range hosts {
		h.nodes[host.ID] = &nodeLink{state: NodeState{
			ID: host.ID, Mode: "websocket", WorkDir: host.WorkDir,
			Address: host.Address, AddressConfigured: true,
		}}
	}
	return h, nil
}

func (h *Hub) saveReportedAddressLocked(id string, previous NodeState, address, workDir string) error {
	if h.registrationPath == "" || (!previous.AddressConfigured && address == "") ||
		(previous.AddressConfigured && previous.Address == address && previous.WorkDir == workDir) {
		return nil
	}
	hosts := []scenario.Host{}
	for node, link := range h.nodes {
		if node != id && link.state.AddressConfigured {
			hosts = append(hosts, scenario.Host{ID: node, Address: link.state.Address, WorkDir: link.state.WorkDir})
		}
	}
	if address != "" {
		hosts = append(hosts, scenario.Host{ID: id, Address: address, WorkDir: workDir})
	}
	return writeJSON(h.registrationPath, hosts)
}

// Prefer an explicitly reported address, then a saved address, then the peer IP.
func (n NodeState) displayAddress(saved string) string {
	if n.AddressConfigured || saved == "" {
		return n.Address
	}
	return saved
}

// RemoveOfflineNode serializes registry changes with agent registration and
// settings saves, then publishes the resulting settings like a normal save.
func (m *Manager) RemoveOfflineNode(ctx context.Context, hub *Hub, id string) (wire.SettingsSync, error) {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	snapshot, err := m.removeOfflineNode(hub, id)
	if err != nil {
		return wire.SettingsSync{}, err
	}
	return (&ClusterTransport{Hub: hub}).SyncSettings(ctx, snapshot), nil
}

func (m *Manager) removeOfflineNode(hub *Hub, id string) (wire.SettingsSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	hub.mu.Lock()
	defer hub.mu.Unlock()
	var empty wire.SettingsSnapshot
	if id == "A" {
		return empty, errors.New("中心本机不能删除")
	}
	link := hub.nodes[id]
	if link != nil && (link.peer != nil || link.state.Online) {
		return empty, errors.New("节点已上线，无法删除")
	}
	if m.active != "" || m.maintenance || hub.sessions[id] != nil {
		return empty, errors.New("任务或环境检查尚未结束，请稍后再删除")
	}
	for _, row := range m.settings.Config.Normalized().Allocations {
		if row.NodeID == id {
			return empty, fmt.Errorf("场景分组 %s 正在使用此节点，请先调整分配并保存场景", row.Role)
		}
	}
	settings := m.settings
	index := slices.IndexFunc(settings.Hosts, func(host scenario.Host) bool { return host.ID == id })
	if index < 0 && link == nil {
		return empty, os.ErrNotExist
	}
	if link != nil {
		if err := hub.saveReportedAddressLocked(id, link.state, "", ""); err != nil {
			return empty, err
		}
	}
	if index >= 0 {
		settings.Hosts = slices.Delete(slices.Clone(settings.Hosts), index, index+1)
		if err := writeJSON(filepath.Join(m.dataDir, "settings.json"), settings); err != nil {
			if link != nil && link.state.AddressConfigured {
				err = errors.Join(err, hub.saveReportedAddressLocked(id, NodeState{}, link.state.Address, link.state.WorkDir))
			}
			return empty, err
		}
	}
	m.settings = settings
	delete(hub.nodes, id)
	return wire.NewSettingsSnapshot(settings.Config, settings.Hosts), nil
}
