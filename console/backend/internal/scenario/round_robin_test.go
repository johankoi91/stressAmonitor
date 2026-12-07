package scenario

import "testing"

func TestRoundRobinHasOneSpeakerAndNoMaterialCoupling(t *testing.T) {
	schedule := AudioSchedule{Mode: "round_robin", WindowMS: 2000, GapMS: 500}
	for elapsed := int64(-1); elapsed < 30000; elapsed += 17 {
		active := 0
		for turn := 0; turn < 3; turn++ {
			if schedule.ActiveTurn(turn, 3, elapsed) {
				active++
			}
		}
		if active > 1 {
			t.Fatal("two publishers speaking at once", elapsed)
		}
		if elapsed >= 0 {
			phase := elapsed % 7500
			want := phase%2500 < 2000
			if (active == 1) != want {
				t.Fatal("incorrect gap or speech window", elapsed)
			}
		}
	}
	for _, tc := range []struct {
		turn int
		at   int64
		want bool
	}{{0, 0, true}, {0, 1999, true}, {0, 2000, false}, {1, 2499, false}, {1, 2500, true}, {1, 4500, false}, {2, 5000, true}, {2, 7000, false}, {0, 7500, true}} {
		if got := schedule.ActiveTurn(tc.turn, 3, tc.at); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	if schedule.ActiveTurn(3, 3, 0) || schedule.ActiveTurn(0, 0, 0) || schedule.ActiveTurn(0, 3, -1) {
		t.Fatal("invalid turn accepted")
	}
	c := indexedExample()
	c.Schedule = schedule
	c.Allocations[2].PublisherAudioFiles = []string{"same.opus"}
	c.Allocations[3].PublisherAudioFiles = []string{"same.opus"}
	// Cover all channels with three publishers, preserving 5 connections/channel.
	for i := 2; i < 4; i++ {
		c.Allocations[i].ChannelCount = 200
		c.Allocations[i].ChannelIndexes = "0-199"
		c.Allocations[i].ReceiversPerChannel = intPtr(0)
	}
	plan, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, assignment := range plan.ChannelAssignments {
		if assignment.Publishers != 3 {
			t.Fatal("incorrect speaker count")
		}
	}
	peers, err := c.AudioPeerIndex([]string{c.ChannelName(0)})
	if err != nil {
		t.Fatal(err)
	}
	for i, peer := range peers[c.ChannelName(0)] {
		if peer.ScheduleSource() != i {
			t.Fatal("round-robin collapsed distinct UIDs into two source groups")
		}
	}
	if peers[c.ChannelName(0)][1].AudioSource != peers[c.ChannelName(0)][2].AudioSource {
		t.Fatal("fixture must share a material but have separate turns")
	}
	c.Schedule.Mode = "staggered"
	peers, err = c.AudioPeerIndex([]string{c.ChannelName(0)})
	if err != nil {
		t.Fatal(err)
	}
	if peers[c.ChannelName(0)][2].ScheduleSource() != 0 {
		t.Fatal("previous continuous mode changed")
	}
	c.Schedule = schedule
	c.Schedule.GapMS = 0
	if err := c.Validate(false); err == nil {
		t.Fatal("unsafe handoff gap accepted")
	}
}

func TestRoundRobinPreparesTrackWithoutSendingBeforeTurnOrAfterEnd(t *testing.T) {
	c := Defaults()
	c.DurationSec = 15
	c.Schedule = AudioSchedule{Mode: "round_robin", WindowMS: 2000, GapMS: 500}
	for _, at := range []int64{-200, -100} {
		if !c.AudioTrackActive(0, 3, at) || c.AudioActive(0, 3, at) {
			t.Fatal("first speech was not prepared silently", at)
		}
	}
	if !c.AudioTrackActive(1, 3, 2300) || c.AudioActive(1, 3, 2300) {
		t.Fatal("next UID was not prepared in handoff gap")
	}
	if !c.AudioTrackActive(0, 3, 2100) || c.AudioActive(0, 3, 2100) || c.AudioTrackActive(0, 3, 2200) {
		t.Fatal("buffered tail was not drained inside the handoff gap")
	}
	if c.AudioTrackActive(0, 3, 14800) || c.AudioActive(0, 3, 15000) {
		t.Fatal("track prepared or spoke beyond task duration")
	}
}
