package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
)

func (a *Agent) syncAudioLibrary(frame wire.Frame, generation uint64) {
	a.audioSerial.Lock()
	defer a.audioSerial.Unlock()
	result := wire.Frame{Type: "result", RequestID: frame.RequestID, AudioVersion: frame.AudioVersion}
	current := func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.audioLatest == generation }
	if !current() {
		result.Error = "已有较新的素材同步请求"
		a.publish(result)
		return
	}
	var err error
	if len(frame.AudioAssets) > 2048 || frame.AudioVersion != wire.AudioVersion(frame.AudioAssets) {
		err = errors.New("素材清单校验失败")
	}
	for _, asset := range frame.AudioAssets {
		if err != nil {
			break
		}
		if !current() {
			err = errors.New("已有较新的素材同步请求")
			break
		}
		ref := "asset:" + asset.ID
		_, err = a.prepareAudio(worker.Request{Config: scenario.Config{AudioInputMode: "opus", AudioFiles: [2]string{ref, ref}}, Assets: []worker.AudioAsset{asset}})
	}
	if err == nil && current() {
		dir := filepath.Join(a.options.WorkDir, "console-runs", "audio-cache")
		err = os.MkdirAll(dir, 0700)
		if err == nil {
			data, _ := json.Marshal(frame.AudioAssets)
			err = os.WriteFile(filepath.Join(dir, "library.json.tmp"), data, 0600)
			if err == nil {
				err = os.Rename(filepath.Join(dir, "library.json.tmp"), filepath.Join(dir, "library.json"))
			}
		}
	}
	if err != nil {
		result.Error = err.Error()
	} else {
		result.AudioCount = len(frame.AudioAssets)
	}
	if current() || frame.RequestID != "" {
		a.publish(result)
	}
}
