package worker

import "testing"

func TestWarmupPacketsKeepFormatAndUseDistinctPadding(t *testing.T) {
	for _, channels := range []int{1, 2} {
		packet := OpusWarmupPacket(channels)
		us, ch := OpusPacketInfo(packet)
		if us != 20000 || ch != channels || len(packet) != 323 {
			t.Fatalf("invalid warmup packet: %d us, %d channels, %d bytes", us, ch, len(packet))
		}
	}
	if OpusWarmupPacket(3) != nil {
		t.Fatal("unsupported channel format accepted")
	}
}
