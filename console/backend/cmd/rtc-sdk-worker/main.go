//go:build linux && cgo && agora_sdk

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	sdk "github.com/AgoraIO-Extensions/Agora-Golang-Server-SDK/v2/go_sdk/rtc"
	"rtcstress/internal/scenario"
	"rtcstress/internal/worker"
)

type emitter struct {
	mu            sync.Mutex
	encoder       *json.Encoder
	host, process string
}

func (e *emitter) send(event worker.Event) {
	if event.Type == "log" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	event.Host = e.host
	event.Process = e.process
	if event.At.IsZero() {
		event.At = time.Now().UTC()
	}
	_ = e.encoder.Encode(event)
}

type remoteStream struct {
	quality    worker.StreamObservation
	traced     atomic.Int64
	source     int
	received   atomic.Bool
	wireBytes  atomic.Int64
	frozen     atomic.Bool
	lastPacket atomic.Int64
	bitrate    atomic.Int64
}
type connection struct {
	senderQuality worker.SenderObservation
	warmupSent    atomic.Uint64
	turnCount     int
	gate          *worker.AudioTurnGate
	speaking      atomic.Bool
	trackStarts   atomic.Uint64
	trackStops    atomic.Uint64
	encodedSent   atomic.Uint64
	framesSent    atomic.Uint64
	mediaMicros   atomic.Uint64
	plan          scenario.Connection
	rtc           *sdk.RtcConnection
	peers         map[string]*remoteStream
	material      atomic.Uint64
	sent          atomic.Uint64
	rx            atomic.Uint64
	decodedFrames atomic.Uint64
	decodedBytes  atomic.Uint64
	frozenEvents  atomic.Uint64
	errors        atomic.Uint64
	bitrate       atomic.Int64
	published     atomic.Bool
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	output := os.NewFile(3, "sdk-events")
	if output == nil {
		fmt.Fprintln(os.Stderr, "event descriptor missing")
		os.Exit(1)
	}
	defer output.Close()
	decoder := json.NewDecoder(io.LimitReader(os.Stdin, 8<<20))
	var request worker.Request
	if err := decoder.Decode(&request); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(request.Plan.Processes) != 1 {
		fmt.Fprintln(os.Stderr, "expected one process plan")
		os.Exit(1)
	}
	process := request.Plan.Processes[0]
	events := &emitter{encoder: json.NewEncoder(output), host: request.Plan.Host, process: process.ID}
	if err := run(ctx, decoder, request, events); err != nil {
		events.send(worker.Event{Type: "error", Message: err.Error()})
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func subscribeEncodedVideo(rtc *sdk.RtcConnection) int {
	return rtc.GetLocalUser().SubscribeAllVideo(&sdk.VideoSubscriptionOptions{
		StreamType:       sdk.VideoStreamHigh,
		EncodedFrameOnly: true,
	})
}

func run(parent context.Context, decoder *json.Decoder, request worker.Request, events *emitter) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	process := request.Plan.Processes[0]
	cfg := request.Config
	traceAudio := os.Getenv("RTC_AUDIO_TRACE") == "1"
	peerIndex, err := cfg.AudioPeerIndex(process.ChannelNames)
	if err != nil {
		return err
	}
	audioScenario := sdk.AudioScenarioChorus
	if cfg.AudioScenario == "standard" {
		audioScenario = sdk.AudioScenarioDefault
	}
	var sampler audioSampler
	var quality *worker.QualityCollector
	if len(cfg.ReportNodeIDs) > 0 {
		quality = worker.NewQualityCollector()
		defer func() { events.send(worker.Event{Type: "report_quality", Quality: quality.Snapshot(true)}) }()
	}
	var epoch atomic.Int64
	failures := make(chan error, 1)
	fail := func(err error) {
		select {
		case failures <- err:
		default:
		}
		cancel()
	}
	go func() {
		for {
			var command worker.Command
			if err := decoder.Decode(&command); err != nil {
				cancel()
				return
			}
			switch command.Type {
			case worker.CancelAudioSnapshot:
				if q := command.Query; q != nil && q.Process == process.ID {
					sampler.cancel(*q)
				}
			case worker.AudioSnapshot:
				if q := command.Query; q != nil && q.Process == process.ID {
					sampler.start(ctx, *q, events)
				}
			case "stop":
				cancel()
				return
			case "begin":
				if command.At.IsZero() {
					command.At = time.Now().UTC().Add(time.Duration(command.DelayMS) * time.Millisecond)
				}
				if err := worker.ValidateAudioEpoch(cfg.Schedule.Mode, command.At, time.Now()); err != nil {
					fail(err)
					return
				}
				if command.At.IsZero() || !epoch.CompareAndSwap(0, command.At.UnixNano()) {
					fail(errors.New("invalid or repeated audio start"))
					return
				}
				events.send(worker.Event{Type: "armed", At: command.At, Message: "Go SDK素材起始时间已设置"})
			}
		}
	}()
	dir := filepath.Join(request.WorkDir, "console-runs", request.TaskID, request.Plan.Host, process.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	files := cfg.MaterialFiles()
	sources := make([][]byte, len(files))
	encoded := make([]*worker.OpusAudio, len(files))
	if cfg.AudioInputMode == "opus" {
		for i := range files {
			audio, err := worker.ReadOpus(files[i], request.WorkDir)
			if err != nil {
				return err
			}
			encoded[i] = audio

		}
	}
	if request.Plan.HasPublishers() && cfg.AudioInputMode != "opus" {
		for source := range files {
			data, err := worker.ReadAudio(files[source], request.WorkDir, cfg.SampleRate, cfg.AudioChannels)
			if err != nil {
				return err
			}
			sources[source] = data
		}
	}
	services := []*sdk.AgoraService{}
	connections := []*connection{}
	var pumps sync.WaitGroup
	defer func() {
		cancel()
		pumps.Wait()
		for _, state := range connections {
			if state.published.Load() {
				_ = state.rtc.UnpublishAudio()
			}
			_ = state.rtc.Disconnect()
			state.rtc.Release()
		}
		for index := len(services) - 1; index >= 0; index-- {
			_ = services[index].Release()
		}
		events.send(worker.Event{Type: "stopped", Message: "SDK connections and services released"})
	}()
	groups := scenario.ServiceGroups(cfg, process)
	logServer, err := cfg.LogUploadServer()
	if err != nil {
		return err
	}
	nativeIDs := map[string]bool{}
	connectionIndex := 0
	for groupIndex, group := range groups {
		if ctx.Err() != nil {
			break
		}
		serviceDir := filepath.Join(dir, fmt.Sprintf("service-%03d", groupIndex+1))
		if err := os.MkdirAll(serviceDir, 0700); err != nil {
			return err
		}
		serviceConfig := sdk.NewAgoraServiceConfig()
		serviceConfig.AppId = cfg.Token
		serviceConfig.EnableAudioProcessor = true
		serviceConfig.EnableAudioDevice = false
		serviceConfig.EnableVideo = true
		serviceConfig.UseDirectCustomAudioTrack = true
		serviceConfig.AudioScenario = audioScenario
		serviceConfig.EnableSteroEncodeMode = 1
		serviceConfig.IdleMode = false
		serviceConfig.APMModel = 0
		serviceConfig.LogPath = filepath.Join(serviceDir, "sdk.log")
		serviceConfig.LogLevel = 0
		if logServer != nil {
			serviceConfig.LogLevel = 1 // INFO supplies the records for native SDK uploads.
		}
		serviceConfig.LogSize = 512
		serviceConfig.ConfigDir = serviceDir
		serviceConfig.DataDir = serviceDir
		service, err := sdk.NewService(serviceConfig)
		if err != nil {
			return fmt.Errorf("service %d: %w", groupIndex+1, err)
		}
		services = append(services, service)
		nativeID := service.NativeID()
		if nativeIDs[nativeID] {
			return errors.New("multiple Service objects reused the same native identity")
		}
		nativeIDs[nativeID] = true
		localAccessConfigured := false
		for _, user := range group {
			if ctx.Err() != nil {
				break
			}
			connectionIndex++
			location := worker.SDKIssue{Service: groupIndex + 1, Connection: connectionIndex}
			var issueMu sync.Mutex
			var joined bool
			var outage *worker.SDKIssue
			reportIssue := func(kind, method string, reason *int) {
				issueMu.Lock()
				defer issueMu.Unlock()
				if ctx.Err() != nil {
					return
				}
				// CONNECTION_CHANGED_SETTING_PROXY_SERVER during initial join is
				// progress. Keep waiting for success, failure or the join deadline.
				if !joined && kind == "reconnecting" && reason != nil && *reason == 11 {
					return
				}
				detail := location
				detail.Kind, detail.SDKMethod, detail.Code, detail.Since = kind, method, reason, time.Now().UTC()
				if outage != nil {
					if outage.Kind == kind && (reason == nil || (outage.Code != nil && *outage.Code == *reason)) {
						return
					}
					detail.Since = outage.Since
				}
				if quality != nil && joined {
					if outage != nil {
						detail.Steps = outage.Steps
					}
					detail.Steps = append(detail.Steps, worker.IssueStep{At: time.Now().UTC(), Method: method, Code: reason})
				}
				outage = &detail
				events.send(worker.Event{Type: "sdk_issue", Channel: user.Channel, UID: user.UID, Issue: &detail})
			}
			connected := func(method string, reason int) {
				issueMu.Lock()
				defer issueMu.Unlock()
				if ctx.Err() != nil {
					return
				}
				if !joined && quality != nil {
					quality.Join(user.Channel)
				}
				joined = true
				if outage != nil {
					resolved := *outage
					now := time.Now().UTC()
					resolved.RecoveredAt = &now
					resolved.RecoveryMethod = method
					if len(resolved.Steps) > 0 {
						resolved.Steps = append(resolved.Steps, worker.IssueStep{At: now, Method: method, Code: &reason})
					}
					events.send(worker.Event{Type: "sdk_issue", Channel: user.Channel, UID: user.UID, Issue: &resolved})
					outage = nil
				}
				events.send(worker.Event{Type: "connected", Channel: user.Channel, UID: user.UID})
			}
			state := &connection{plan: user}
			publisher := user.AudioSource >= 0
			role := sdk.ClientRoleAudience
			if publisher {
				role = sdk.ClientRoleBroadcaster
			}
			connectionConfig := &sdk.RtcConnectionConfig{AutoSubscribeAudio: true, AutoSubscribeVideo: true, EnableAudioRecordingOrPlayout: true, ClientRole: role, ChannelProfile: sdk.ChannelProfileLiveBroadcasting, ChannelType: sdk.ChannelTypeStandard, AudioRecvEncodedFrame: false}
			publishConfig := sdk.NewRtcConPublishConfig()
			publishConfig.IsPublishAudio = publisher
			publishConfig.IsPublishVideo = false
			publishConfig.AudioScenario = audioScenario
			publishConfig.AudioProfile = sdk.AudioProfileDefault
			if publisher && cfg.AudioInputMode == "opus" {
				publishConfig.AudioPublishType = sdk.AudioPublishTypeEncodedPcm
			}
			if !publisher {
				publishConfig.AudioPublishType = sdk.AudioPublishTypeNoPublish
			}
			rtc := service.NewRtcConnection(connectionConfig, publishConfig)
			if rtc == nil {
				return fmt.Errorf("create connection %s/%d", user.Channel, user.UID)
			}
			state.rtc = rtc
			connections = append(connections, state)
			peers := peerIndex[user.Channel]
			state.turnCount = len(peers)
			if publisher && cfg.Schedule.Mode == "round_robin" {
				gate, err := worker.NewAudioTurnGate(rtc, cfg.AudioInputMode != "opus")
				if err != nil {
					return err
				}
				state.gate = gate
			}
			state.peers = make(map[string]*remoteStream, len(peers))
			for _, peer := range peers {
				if peer.UID == user.UID {
					continue
				}
				state.peers[strconv.FormatUint(peer.UID, 10)] = &remoteStream{source: peer.AudioSource}
			}
			if publisher && cfg.AudioInputMode != "opus" && rtc.ConfigurePcmBuffer(20, 10) < 0 {
				return fmt.Errorf("configure PCM buffer %s/%d", user.Channel, user.UID)
			}
			if ret := rtc.RegisterObserver(&sdk.RtcConnectionObserver{
				OnConnected:   func(_ *sdk.RtcConnection, _ *sdk.RtcConnectionInfo, code int) { connected("OnConnected", code) },
				OnReconnected: func(_ *sdk.RtcConnection, _ *sdk.RtcConnectionInfo, code int) { connected("OnReconnected", code) },
				OnReconnecting: func(_ *sdk.RtcConnection, _ *sdk.RtcConnectionInfo, code int) {
					reportIssue("reconnecting", "OnReconnecting", &code)
				},
				OnConnectionLost: func(_ *sdk.RtcConnection, _ *sdk.RtcConnectionInfo) { reportIssue("lost", "OnConnectionLost", nil) },
				OnDisconnected: func(_ *sdk.RtcConnection, _ *sdk.RtcConnectionInfo, code int) {
					reportIssue("disconnected", "OnDisconnected", &code)
					events.send(worker.Event{Type: "disconnected", Channel: user.Channel, UID: user.UID})
				},
				OnConnectionFailure: func(_ *sdk.RtcConnection, _ *sdk.RtcConnectionInfo, code int) {
					if ctx.Err() == nil {
						reportIssue("failure", "OnConnectionFailure", &code)
						fail(fmt.Errorf("OnConnectionFailure %s/%d reason=%d", user.Channel, user.UID, code))
					}
				},
			}); ret < 0 {
				return fmt.Errorf("register connection observer: %d", ret)
			}
			if ret := rtc.RegisterLocalUserObserver(&sdk.LocalUserObserver{
				OnUserAudioTrackSubscribed: func(_ *sdk.LocalUser, uid string, _ *sdk.RemoteAudioTrack) {
					if peer := state.peers[uid]; quality != nil && peer != nil {
						quality.Subscribe(&peer.quality)
					}
				},
				OnUserAudioTrackStateChanged: func(_ *sdk.LocalUser, uid string, _ *sdk.RemoteAudioTrack, status, _, _ int) {
					if peer := state.peers[uid]; peer != nil {
						const frozen = 3 // REMOTE_AUDIO_STATE_FROZEN
						if previous := peer.frozen.Swap(status == frozen); !previous && status == frozen {
							state.frozenEvents.Add(1)
						}
					}
				},
				OnAudioTrackPublishSuccess: func(_ *sdk.LocalUser, _ *sdk.LocalAudioTrack) {
					if quality != nil && publisher {
						quality.Publish(user.Channel, &state.senderQuality)
					}
				},
				OnLocalAudioTrackStatistics: func(_ *sdk.LocalUser, stats *sdk.LocalAudioTrackStats) {
					if quality != nil && publisher {
						quality.Local(&state.senderQuality, time.Now(), int(stats.TxAudioKbps), stats.TxPacketLossRate)
					}
					state.bitrate.Store(int64(stats.TxAudioKbps))
					sampler.local(user.Channel, user.UID, stats)
				},
				OnRemoteAudioTrackStatistics: func(_ *sdk.LocalUser, uid string, stats *sdk.RemoteAudioTrackStats) {
					sampler.remote(user.Channel, user.UID, uid, stats)
					if peer := state.peers[uid]; peer != nil {
						if quality != nil {
							quality.Remote(&peer.quality, time.Now(), stats.ReceivedBitrate, stats.AudioLossRate, stats.NetworkTransportDelay, stats.FrozenRate)
						}
						peer.bitrate.Store(int64(stats.ReceivedBitrate))
						if bytes := stats.ReceivedBytes; bytes >= 0 {
							last := peer.wireBytes.Swap(bytes)
							delta := bytes - last
							if delta < 0 {
								delta = bytes
							} // SDK track counters reset on resubscription.
							if delta > 0 {
								state.rx.Add(uint64(delta))
								peer.lastPacket.Store(time.Now().UnixNano())
							}
						}
					}
				},
			}); ret < 0 {
				return fmt.Errorf("register local observer: %d", ret)
			}
			if ret := subscribeEncodedVideo(rtc); ret != 0 {
				return fmt.Errorf("SubscribeAllVideo %s/%d: %d", user.Channel, user.UID, ret)
			}
			if ret := rtc.GetLocalUser().SetPlaybackAudioFrameBeforeMixingParameters(1, 16000); ret != 0 {
				return fmt.Errorf("configure PCM receive format %s/%d: %d", user.Channel, user.UID, ret)
			}
			if ret := rtc.RegisterAudioFrameObserver(&sdk.AudioFrameObserver{OnPlaybackAudioFrameBeforeMixing: func(_ *sdk.LocalUser, _ string, remote string, frame *sdk.AudioFrame, _ sdk.VadState, _ *sdk.AudioFrame) bool {
				peer := state.peers[remote]
				if peer == nil || frame == nil || len(frame.Buffer) == 0 {
					return true
				}
				state.decodedFrames.Add(1)
				state.decodedBytes.Add(uint64(len(frame.Buffer)))
				peer.received.Store(true)
				if traceAudio && epoch.Load() > 0 {
					now := time.Now()
					previous := peer.traced.Load()
					if now.UnixNano()-previous >= int64(200*time.Millisecond) && peer.traced.CompareAndSwap(previous, now.UnixNano()) {
						remoteUID, _ := strconv.ParseUint(remote, 10, 64)
						source := peer.source
						events.send(worker.Event{Type: "audio_received", Channel: user.Channel, UID: user.UID, RemoteUID: remoteUID, Source: &source, At: now.UTC()})
					}
				}
				return true
			}}, 0, nil); ret != 0 {
				return fmt.Errorf("register PCM receive observer %s/%d: %d", user.Channel, user.UID, ret)
			}
			// The private AP parameters must be applied after creating a
			// Connection but before Connect, as required by SDK 2.6.6.
			if !localAccessConfigured {
				if err := configureLocalAccessPoint(service, cfg, logServer); err != nil {
					return err
				}
				localAccessConfigured = true
			}
			if cfg.VOSIP != "" {
				parameter, _ := json.Marshal(map[string]any{"rtc.vos_list": []string{fmt.Sprintf("%s:%d", cfg.VOSIP, cfg.VOSPort)}})
				if result := rtc.GetAgoraParameter().SetParameters(string(parameter)); result < 0 {
					return fmt.Errorf("RTN parameter: %d", result)
				}
			}
			// The supplied 32-character value is the private deployment AppId;
			// no expiring RTC token is configured for this environment.
			events.send(worker.Event{Type: "sdk_joining", Channel: user.Channel, UID: user.UID, Issue: &location})
			if result := rtc.Connect("", user.Channel, strconv.FormatUint(user.UID, 10), ""); result < 0 {
				reportIssue("connect_return", "RtcConnection.Connect", &result)
				return fmt.Errorf("RtcConnection.Connect %s/%d return=%d", user.Channel, user.UID, result)
			}
			if publisher {
				pumps.Add(1)
				go func() {
					defer pumps.Done()
					if cfg.AudioInputMode == "opus" {
						pumpEncoded(ctx, state, encoded[user.AudioSource], cfg, &epoch, events)
					} else {
						pump(ctx, state, sources[user.AudioSource], cfg, &epoch, events)
					}
				}()
			}
		}
	}
	ids := make([]string, 0, len(services))
	for _, service := range services {
		ids = append(ids, service.NativeID())
	}
	var lastQuality time.Time
	var lastTX, lastRX uint64
	report := func() {
		if quality != nil && time.Since(lastQuality) >= 5*time.Second {
			lastQuality = time.Now()
			events.send(worker.Event{Type: "report_quality", Quality: quality.Snapshot(false)})
		}
		stats := &worker.SDKStats{Version: "Go SDK 2.6.6 / native 4.6.31.135", Layout: cfg.ServiceLayout, Services: len(services), Connections: len(connections), ServiceIDs: ids, DecodeEnabled: true}
		stats.AudioInputMode = cfg.Normalized().AudioInputMode
		stats.EncodingEnabled = cfg.AudioInputMode != "opus"
		stats.AudioScenario = cfg.Normalized().AudioScenario
		stats.SendMode = cfg.Schedule.Mode
		stats.PID = os.Getpid()
		if data, err := os.ReadFile("/proc/self/status"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				fields := strings.Fields(line)
				if len(fields) > 1 {
					if fields[0] == "VmRSS:" {
						n, _ := strconv.ParseUint(fields[1], 10, 64)
						stats.RSSBytes = n * 1024
					}
					if fields[0] == "Threads:" {
						stats.Threads, _ = strconv.Atoi(fields[1])
					}
				}
			}
		}
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		stats.GoHeapBytes = memory.HeapAlloc
		for _, state := range connections {
			if cfg.Schedule.Mode == "round_robin" && state.plan.AudioSource >= 0 {
				if state.speaking.Load() {
					stats.SpeakingConnections++
				} else {
					stats.WaitingConnections++
				}
				stats.TrackStarts += state.trackStarts.Load()
				stats.TrackStops += state.trackStops.Load()
			}
			stats.EncodedSent += state.encodedSent.Load()
			stats.WarmupSent += state.warmupSent.Load()
			stats.AudioFramesSent += state.framesSent.Load()
			stats.AudioSentMicros += state.mediaMicros.Load()
			stats.PCMSent += state.sent.Load()
			stats.EncodedReceived += state.rx.Load()
			stats.DecodedFrames += state.decodedFrames.Load()
			stats.DecodedBytes += state.decodedBytes.Load()
			stats.AudioFrozenEvents += state.frozenEvents.Load()
			stats.SendErrors += state.errors.Load()
			stats.SendBitrateKbps += int(state.bitrate.Load())
			for _, peer := range state.peers {
				stats.ReceiveBitrateKbps += int(peer.bitrate.Load())
				stats.ExpectedStreams++
				if at := peer.lastPacket.Load(); at > 0 && time.Since(time.Unix(0, at)) < 5*time.Second {
					stats.ActiveStreams++
				}
				if peer.received.Load() {
					stats.ReceivedStreams++
				}
			}
		}
		events.send(worker.Event{Type: "traffic", TX: stats.PCMSent + stats.EncodedSent - lastTX, RX: stats.EncodedReceived - lastRX})
		lastTX = stats.PCMSent + stats.EncodedSent
		lastRX = stats.EncodedReceived
		events.send(worker.Event{Type: "sdk_stats", SDK: stats})

	}
	report()
	defer report()
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			select {
			case err := <-failures:
				return err
			default:
				return nil
			}
		case err := <-failures:
			return err
		case <-timer.C:
			report()
		}
	}
}
func pump(ctx context.Context, state *connection, data []byte, cfg scenario.Config, epoch *atomic.Int64, events *emitter) {
	defer func() {
		if state.gate != nil {
			updateTurn(state, false, false, events)
		}
	}()
	frame := make([]byte, cfg.SampleRate/100*cfg.AudioChannels*2)
	cursor := worker.AudioMaterialCursor{}
	timer := time.NewTicker(10 * time.Millisecond)
	defer timer.Stop()
	lastNotify := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			start := epoch.Load()
			if start == 0 {
				continue
			}
			elapsed := time.Now().Sub(time.Unix(0, start))
			active := elapsed >= 0 && cfg.AudioActive(state.plan.ScheduleSource(), state.turnCount, elapsed.Milliseconds())
			if active {
				cursor.BeginRound(cfg, state.plan.ScheduleSource(), state.turnCount, elapsed.Milliseconds())
			}
			if state.gate != nil {
				if !updateTurn(state, cfg.AudioTrackActive(state.plan.ScheduleSource(), state.turnCount, elapsed.Milliseconds()), active, events) {
					return
				}
				if !state.gate.Active {
					continue
				}
			}
			if !active && !state.published.Load() {
				continue
			}
			if !state.published.Load() {
				if result := state.rtc.PublishAudio(); result < 0 {
					state.errors.Add(1)
					continue
				}
				state.published.Store(true)
			}
			if active {
				worker.CopyLoop(frame, data, &cursor.Position)
			} else {
				clear(frame)
			}
			result := state.rtc.PushAudioPcmData(frame, cfg.SampleRate, cfg.AudioChannels, 0)
			if result != 0 {
				state.errors.Add(1)
				continue
			}
			state.framesSent.Add(1)
			state.mediaMicros.Add(10000)
			state.sent.Add(uint64(len(frame)))
			if active {
				value := state.material.Add(uint64(len(frame)))
				if lastNotify.IsZero() || time.Since(lastNotify) >= 2*time.Second {
					source := state.plan.AudioSource
					events.send(worker.Event{Type: "audio", Channel: state.plan.Channel, UID: state.plan.UID, Source: &source, Bytes: value})
					lastNotify = time.Now()
				}
			}
		}
	}
}

func pumpEncoded(ctx context.Context, state *connection, audio *worker.OpusAudio, cfg scenario.Config, epoch *atomic.Int64, events *emitter) {
	defer func() {
		if state.gate != nil {
			updateTurn(state, false, false, events)
		}
	}()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	cursor := worker.AudioMaterialCursor{}
	firstInRound := false
	lastNotify := time.Time{}
	info := &sdk.EncodedAudioFrameInfo{Speech: true, Codec: sdk.AudioCodecOpus, SampleRateHz: 48000, SamplesPerChannel: 960, NumberOfChannels: audio.Channels, CaptureTimeMs: -1}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			start := epoch.Load()
			if start == 0 {
				continue
			}
			elapsed := time.Since(time.Unix(0, start))
			active := elapsed >= 0 && cfg.AudioActive(state.plan.ScheduleSource(), state.turnCount, elapsed.Milliseconds())
			if active && cursor.BeginRound(cfg, state.plan.ScheduleSource(), state.turnCount, elapsed.Milliseconds()) {
				firstInRound = true
			}
			if state.gate != nil && !updateTurn(state, cfg.AudioTrackActive(state.plan.ScheduleSource(), state.turnCount, elapsed.Milliseconds()), active, events) {
				return
			}
			if !active {
				if state.gate != nil && state.gate.Active {
					warmup := worker.OpusWarmupPacket(audio.Channels)
					if ret := state.rtc.PushAudioEncodedData(warmup, info); ret != 0 {
						state.errors.Add(1)
						continue
					}
					state.warmupSent.Add(uint64(len(warmup)))
					state.encodedSent.Add(uint64(len(warmup)))
					state.framesSent.Add(1)
					state.mediaMicros.Add(20000)
				}
				continue
			}
			if !state.published.Load() {
				if ret := state.rtc.PublishAudio(); ret < 0 {
					state.errors.Add(1)
					continue
				}
				state.published.Store(true)
			}
			packet := audio.Packets[cursor.Position]
			if ret := state.rtc.PushAudioEncodedData(packet, info); ret != 0 {
				state.errors.Add(1)
				continue
			}
			if firstInRound && os.Getenv("RTC_AUDIO_TRACE") == "1" {
				source := state.plan.AudioSource
				events.send(worker.Event{Type: "audio_material_start", Channel: state.plan.Channel, UID: state.plan.UID, Source: &source, Message: fmt.Sprintf("%x", sha256.Sum256(packet))})
			}
			firstInRound = false
			cursor.Position = (cursor.Position + 1) % len(audio.Packets)
			state.encodedSent.Add(uint64(len(packet)))
			state.framesSent.Add(1)
			state.mediaMicros.Add(20000)
			material := state.material.Add(uint64(len(packet)))
			if lastNotify.IsZero() || time.Since(lastNotify) >= 2*time.Second {
				source := state.plan.AudioSource
				events.send(worker.Event{Type: "audio", Channel: state.plan.Channel, UID: state.plan.UID, Source: &source, Bytes: material})
				lastNotify = time.Now()
			}
		}
	}
}

func updateTurn(state *connection, enabled, speaking bool, events *emitter) bool {
	changed, err := state.gate.SetActive(enabled)
	state.published.Store(state.gate.Published)
	if err != nil {
		state.errors.Add(1)
		events.send(worker.Event{Type: "error", Channel: state.plan.Channel, UID: state.plan.UID, Message: err.Error()})
		return false
	}
	if changed {
		if enabled {
			state.trackStarts.Add(1)
		} else {
			state.trackStops.Add(1)
		}
	}
	if previous := state.speaking.Swap(speaking); previous != speaking && os.Getenv("RTC_AUDIO_TRACE") == "1" {
		phase := "waiting"
		if speaking {
			phase = "speaking"
		}
		source := state.plan.AudioSource
		events.send(worker.Event{Type: "audio_turn", Channel: state.plan.Channel, UID: state.plan.UID, Source: &source, Message: phase})
	}

	return true
}
