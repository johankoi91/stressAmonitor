package worker

import (
	"reflect"
	"testing"
	"time"
)

type fakeAudioTrack struct {
	calls []string
	fail  bool
}

func (f *fakeAudioTrack) PublishAudio() int {
	f.calls = append(f.calls, "publish")
	if f.fail {
		return -1
	}
	return 0
}
func (f *fakeAudioTrack) SetAudioEnabled(active bool) int {
	if active {
		f.calls = append(f.calls, "enable")
	} else {
		f.calls = append(f.calls, "disable")
	}
	return 0
}
func (f *fakeAudioTrack) ClearAudioBuffer() int { f.calls = append(f.calls, "clear"); return 0 }
func TestTrackGateKeepsPublicationAndClearsWaitingBuffer(t *testing.T) {
	track := &fakeAudioTrack{}
	gate, err := NewAudioTurnGate(track, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, active := range []bool{false, true, true, false, false, true} {
		if _, err := gate.SetActive(active); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"disable", "publish", "enable", "disable", "clear", "enable"}
	if !reflect.DeepEqual(track.calls, want) || !gate.Published || !gate.Active {
		t.Fatal(track.calls)
	}
	track = &fakeAudioTrack{fail: true}
	gate, _ = NewAudioTurnGate(track, true)
	if _, err := gate.SetActive(true); err == nil || gate.Published || gate.Active {
		t.Fatal("publish failure was hidden")
	}
}
func TestRoundRobinRejectsLateEpochWithoutChangingLegacyMode(t *testing.T) {
	now := time.Now()
	if ValidateAudioEpoch("round_robin", now, now) == nil {
		t.Fatal("late round-robin start accepted")
	}
	if err := ValidateAudioEpoch("round_robin", now.Add(time.Second), now); err != nil {
		t.Fatal(err)
	}
	if err := ValidateAudioEpoch("staggered", now.Add(-time.Second), now); err != nil {
		t.Fatal("legacy start behavior changed")
	}
}

func TestEncodedTrackDoesNotUsePCMBufferAPI(t *testing.T) {
	track := &fakeAudioTrack{}
	gate, err := NewAudioTurnGate(track, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, active := range []bool{true, false, true, false} {
		if _, err := gate.SetActive(active); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"disable", "publish", "enable", "disable", "enable", "disable"}
	if !reflect.DeepEqual(track.calls, want) {
		t.Fatal(track.calls)
	}
}
