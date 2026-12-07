//go:build linux && cgo && agora_sdk

package main

import (
	"context"
	"strconv"
	"sync/atomic"
	"time"

	sdk "github.com/AgoraIO-Extensions/Agora-Golang-Server-SDK/v2/go_sdk/rtc"
	"rtcstress/internal/worker"
)

type audioCapture struct {
	q        worker.AudioQuery
	canceled chan struct{}
	peer     string
	local    chan worker.LocalAudioSample
	remote   chan worker.RemoteAudioSample
}

type audioSampler struct{ active atomic.Pointer[audioCapture] }

func (s *audioSampler) cancel(q worker.AudioQuery) {
	current := s.active.Load()
	if current != nil && current.q == q && s.active.CompareAndSwap(current, nil) {
		close(current.canceled)
	}
}

func (s *audioSampler) start(ctx context.Context, q worker.AudioQuery, events *emitter) {
	c := &audioCapture{q: q, canceled: make(chan struct{}), peer: strconv.FormatUint(q.RemoteUID, 10), local: make(chan worker.LocalAudioSample, 1), remote: make(chan worker.RemoteAudioSample, 1)}
	if !s.active.CompareAndSwap(nil, c) {
		events.send(worker.Event{Type: worker.AudioSnapshot, Sample: &worker.AudioSample{AudioQuery: q, Error: "该进程正在采样"}})
		return
	}
	go func() {
		result := worker.AudioSample{AudioQuery: q}
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		local := c.local
		var remote chan worker.RemoteAudioSample
		if q.RemoteUID != 0 {
			remote = c.remote
		}
		for local != nil || remote != nil {
			select {
			case v := <-local:
				result.Local = &v
				local = nil
			case v := <-remote:
				result.Remote = &v
				remote = nil
			case <-timer.C:
				local = nil
				remote = nil
			case <-c.canceled:
				return
			case <-ctx.Done():
				s.active.CompareAndSwap(c, nil)
				return
			}
		}
		if !s.active.CompareAndSwap(c, nil) {
			return
		}
		events.send(worker.Event{Type: worker.AudioSnapshot, Sample: &result})
	}()
}

func (s *audioSampler) local(channel string, uid uint64, stats *sdk.LocalAudioTrackStats) {
	c := s.active.Load()
	if c == nil || c.q.UID != uid || c.q.Channel != channel {
		return
	}
	v := worker.LocalAudioSample{At: time.Now().UTC(), TxKbps: stats.TxAudioKbps, RxKbps: stats.RxAudioKbps, TxBytes: stats.TxAudioBytes, RxBytes: stats.RxAudioBytes, TxLoss: stats.TxPacketLossRate, RxLoss: stats.RxPacketLossRate, DelayMs: stats.LastmileDelayMs}
	select {
	case c.local <- v:
	default:
	}
}

func (s *audioSampler) remote(channel string, uid uint64, peer string, stats *sdk.RemoteAudioTrackStats) {
	c := s.active.Load()
	if c == nil || c.q.UID != uid || c.q.Channel != channel || c.q.RemoteUID == 0 || c.peer != peer {
		return
	}
	v := worker.RemoteAudioSample{At: time.Now().UTC(), Kbps: stats.ReceivedBitrate, Bytes: stats.ReceivedBytes, FrameLoss: stats.AudioLossRate, JitterMs: stats.JitterBufferDelay, FrozenMs: stats.TotalFrozenTime}
	select {
	case c.remote <- v:
	default:
	}
}
