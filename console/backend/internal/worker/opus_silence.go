package worker

import _ "embed"

// These valid 20 ms, 48 kHz Opus silence packets carry a padding marker so
// receive-side verification can distinguish transport warmup from material.
//
//go:embed silence/mono.packet
var opusWarmupMono []byte

//go:embed silence/stereo.packet
var opusWarmupStereo []byte

func OpusWarmupPacket(channels int) []byte {
	if channels == 1 {
		return opusWarmupMono
	}
	if channels == 2 {
		return opusWarmupStereo
	}
	return nil
}
