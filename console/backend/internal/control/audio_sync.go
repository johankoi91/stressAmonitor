package control

import (
	"context"
	"log"
	"net/http"
	"rtcstress/internal/wire"
	"rtcstress/internal/worker"
	"sort"
	"strconv"
	"time"
)

func (h *Hub) SetAudioLibrary(assets []worker.AudioAsset) {
	h.settingsMu.Lock()
	defer h.settingsMu.Unlock()
	if len(assets) < len(h.audioAssets) {
		assets = append([]worker.AudioAsset(nil), h.audioAssets...)
	}
	h.audioAssets = append([]worker.AudioAsset(nil), assets...)
	h.audioVersion = wire.AudioVersion(assets)
}
func (h *Hub) SyncAudioLibrary(ctx context.Context, assets []worker.AudioAsset) wire.SettingsSync {
	type delivery struct {
		node, id string
		result   chan wire.Frame
		err      error
	}
	report := wire.SettingsSync{Version: wire.AudioVersion(assets), Applied: []string{"A"}, Failed: map[string]string{}}
	h.settingsMu.Lock()
	if len(assets) < len(h.audioAssets) {
		assets = append([]worker.AudioAsset(nil), h.audioAssets...)
	}
	h.audioAssets = append([]worker.AudioAsset(nil), assets...)
	report.Version = wire.AudioVersion(assets)
	h.audioVersion = report.Version
	h.mu.Lock()
	deliveries := []*delivery{}
	for node, link := range h.nodes {
		if !link.state.Online || link.peer == nil {
			continue
		}
		link.audioTarget = report.Version
		link.state.AudioError = ""
		d := &delivery{node: node, id: "audio-" + strconv.FormatUint(h.ids.Add(1), 10), result: make(chan wire.Frame, 1)}
		h.pending[d.id] = rpcWait{node: node, result: d.result}
		deliveries = append(deliveries, d)
	}
	h.mu.Unlock()
	for _, d := range deliveries {
		d.err = h.send(d.node, wire.Frame{Type: "audio_library", RequestID: d.id, AudioVersion: report.Version, AudioAssets: assets})
	}
	h.settingsMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for _, d := range deliveries {
		if d.err != nil {
			report.Failed[d.node] = "素材同步指令发送失败"
		} else {
			select {
			case frame := <-d.result:
				if frame.Error != "" {
					report.Failed[d.node] = frame.Error
				} else if frame.AudioVersion != report.Version || frame.AudioCount != len(assets) {
					report.Failed[d.node] = "节点素材清单不一致"
				} else {
					report.Applied = append(report.Applied, d.node)
				}
			case <-ctx.Done():
				report.Failed[d.node] = "等待素材同步确认超时，请重试"
			}
		}
		h.mu.Lock()
		delete(h.pending, d.id)
		h.mu.Unlock()
		log.Printf("节点 %s 素材同步结果，版本=%.64q 清单数量=%d requestId=%s 错误=%.256q", d.node, report.Version, len(assets), d.id, report.Failed[d.node])
	}
	sort.Strings(report.Applied)
	return report
}
func (h *HTTP) audioLibraryRoutes(mux *http.ServeMux) {
	if h.Hub != nil {
		h.Hub.SetAudioLibrary(h.Manager.audio.Assets())
		h.Manager.audio.OnChanged = func() {
			assets := h.Manager.audio.Assets()
			h.Hub.SetAudioLibrary(assets)
			h.Hub.PushAudioLibrary(assets)
		}
	}
	mux.HandleFunc("GET /api/audio/library", func(w http.ResponseWriter, r *http.Request) {
		assets := h.Manager.audio.Assets()
		reply(w, 200, map[string]any{"version": wire.AudioVersion(assets), "count": len(assets), "nodes": h.Manager.Nodes()})
	})
	mux.HandleFunc("POST /api/audio/sync", func(w http.ResponseWriter, r *http.Request) {
		assets := h.Manager.audio.Assets()
		report := wire.SettingsSync{Version: wire.AudioVersion(assets), Applied: []string{"A"}}
		if h.Hub != nil {
			report = h.Hub.SyncAudioLibrary(r.Context(), assets)
		}
		reply(w, 200, map[string]any{"sync": report, "count": len(assets)})
	})
}

func (h *Hub) PushAudioLibrary(assets []worker.AudioAsset) {
	h.settingsMu.Lock()
	defer h.settingsMu.Unlock()
	if len(assets) < len(h.audioAssets) {
		return
	}
	h.audioAssets = append([]worker.AudioAsset(nil), assets...)
	h.audioVersion = wire.AudioVersion(assets)
	h.mu.Lock()
	peers := []*wire.Peer{}
	for _, link := range h.nodes {
		if link.state.Online && link.peer != nil {
			link.audioTarget = h.audioVersion
			link.state.AudioError = ""
			peers = append(peers, link.peer)
		}
	}
	h.mu.Unlock()
	for _, peer := range peers {
		_ = peer.Send(wire.Frame{Type: "audio_library", AudioAssets: assets, AudioVersion: h.audioVersion})
	}
}
