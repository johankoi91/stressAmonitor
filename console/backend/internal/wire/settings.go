package wire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"rtcstress/internal/scenario"
)

type SettingsSnapshot struct {
	Version string          `json:"version"`
	Config  scenario.Config `json:"config"`
	Hosts   []scenario.Host `json:"hosts"`
}

func NewSettingsSnapshot(config scenario.Config, hosts []scenario.Host) SettingsSnapshot {
	config.ReportNodeIDs = nil // Report selection is local to the center.
	config.NotifyAddress = nil // Completion delivery belongs to the center, not to SDK execution nodes.
	data, _ := json.Marshal(struct {
		Config scenario.Config `json:"config"`
		Hosts  []scenario.Host `json:"hosts"`
	}{config, hosts})
	var snapshot SettingsSnapshot
	_ = json.Unmarshal(data, &snapshot)
	digest := sha256.Sum256(data)
	snapshot.Version = hex.EncodeToString(digest[:])
	return snapshot
}

type SettingsSync struct {
	Version string            `json:"version"`
	Applied []string          `json:"applied"`
	Failed  map[string]string `json:"failed,omitempty"`
}
