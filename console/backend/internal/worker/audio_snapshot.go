package worker

import "time"

const AudioSnapshot = "audio_snapshot"
const CancelAudioSnapshot = "cancel_audio_snapshot"

type AudioQuery struct {
	ID        string `json:"id"`
	Process   string `json:"process"`
	Channel   string `json:"channel"`
	UID       uint64 `json:"uid"`
	RemoteUID uint64 `json:"remoteUid,omitempty"`
}

type LocalAudioSample struct {
	At      time.Time `json:"at"`
	TxKbps  uint16    `json:"txKbps"`
	RxKbps  uint16    `json:"rxKbps"`
	TxBytes uint32    `json:"txBytes"`
	RxBytes uint32    `json:"rxBytes"`
	TxLoss  int       `json:"txLoss"`
	RxLoss  int       `json:"rxLoss"`
	DelayMs uint16    `json:"delayMs"`
}

type RemoteAudioSample struct {
	At        time.Time `json:"at"`
	Kbps      int       `json:"kbps"`
	Bytes     int64     `json:"bytes"`
	FrameLoss int       `json:"frameLoss"`
	JitterMs  int       `json:"jitterMs"`
	FrozenMs  int       `json:"frozenMs"`
}

type AudioSample struct {
	AudioQuery
	Local  *LocalAudioSample  `json:"local,omitempty"`
	Remote *RemoteAudioSample `json:"remote,omitempty"`
	Error  string             `json:"error,omitempty"`
}
