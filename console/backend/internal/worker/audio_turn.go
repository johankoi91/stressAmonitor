package worker

import (
	"fmt"
	"time"
)

type AudioTrackControl interface {
	PublishAudio() int
	SetAudioEnabled(bool) int
	ClearAudioBuffer() int
}

// AudioTurnGate is owned by a connection's sending goroutine. A waiting UID
// stays published and subscribed; its source cursor is advanced only on sends.
type AudioTurnGate struct {
	track       AudioTrackControl
	clearBuffer bool
	Published   bool
	Active      bool
}

func NewAudioTurnGate(track AudioTrackControl, clearBuffer bool) (*AudioTurnGate, error) {
	if ret := track.SetAudioEnabled(false); ret < 0 {
		return nil, fmt.Errorf("disable audio track: %d", ret)
	}
	return &AudioTurnGate{track: track, clearBuffer: clearBuffer}, nil
}

func (g *AudioTurnGate) SetActive(active bool) (bool, error) {
	if active == g.Active {
		return false, nil
	}
	if active {
		if !g.Published {
			if ret := g.track.PublishAudio(); ret < 0 {
				return false, fmt.Errorf("publish audio track: %d", ret)
			}
			g.Published = true
		}
		if ret := g.track.SetAudioEnabled(true); ret < 0 {
			return false, fmt.Errorf("enable audio track: %d", ret)
		}
		g.Active = true
	} else {
		if ret := g.track.SetAudioEnabled(false); ret < 0 {
			return false, fmt.Errorf("disable audio track: %d", ret)
		}
		g.Active = false
		if ret := 0; g.clearBuffer {
			ret = g.track.ClearAudioBuffer()
			if ret < 0 {
				return true, fmt.Errorf("clear audio buffer: %d", ret)
			}
		}
	}
	return true, nil
}

func ValidateAudioEpoch(mode string, at, now time.Time) error {
	if mode == "round_robin" && at.Before(now.Add(250*time.Millisecond)) {
		return fmt.Errorf("轮次交替启动时间已过或距离不足 250 毫秒，请重新启动任务")
	}
	return nil
}
