package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"rtcstress/internal/wire"
)

func (a *Agent) applySettings(snapshot wire.SettingsSnapshot) error {
	if snapshot.Version != wire.NewSettingsSnapshot(snapshot.Config, snapshot.Hosts).Version {
		return errors.New("配置版本校验失败")
	}
	if err := snapshot.Config.Validate(false); err != nil {
		return err
	}
	directory := filepath.Join(a.options.WorkDir, "console-runs", ".node-"+a.options.Node)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	path := filepath.Join(directory, "settings.json")
	if err := os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	a.mu.Lock()
	a.settings = &snapshot
	a.mu.Unlock()
	return nil
}
