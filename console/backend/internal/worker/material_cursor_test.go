package worker

import (
	"bytes"
	"testing"

	"rtcstress/internal/scenario"
)

func TestEveryRoundReplaysMaterialFromBeginning(t *testing.T) {
	cfg := scenario.Defaults()
	cfg.Schedule = scenario.AudioSchedule{Mode: "round_robin", WindowMS: 1000, GapMS: 500}
	cursor := AudioMaterialCursor{}
	material := []byte{1, 2, 3, 4, 5, 6}
	frame := make([]byte, 2)
	for _, elapsed := range []int64{0, 3000, 9000} {
		if !cursor.BeginRound(cfg, 0, 2, elapsed) {
			t.Fatal("new round did not restart, including after a skipped round")
		}
		CopyLoop(frame, material, &cursor.Position)
		if !bytes.Equal(frame, material[:2]) {
			t.Fatal("first PCM frame was not the beginning of the material")
		}
		if cursor.BeginRound(cfg, 0, 2, elapsed+20) || cursor.Position != 2 {
			t.Fatal("position reset again inside the same speaking window")
		}
		if cursor.BeginRound(cfg, 0, 2, elapsed+1100) || cursor.Position != 2 {
			t.Fatal("silence/preparation advanced or reset material")
		}
	}
}

func TestPacketCursorStartsAtZeroForEachUIDTurn(t *testing.T) {
	cfg := scenario.Defaults()
	cfg.Schedule = scenario.AudioSchedule{Mode: "round_robin", WindowMS: 1000, GapMS: 500}
	cursor := AudioMaterialCursor{Position: 7}
	if cursor.BeginRound(cfg, 1, 3, 1400) || cursor.Position != 7 {
		t.Fatal("warmup changed packet position")
	}
	for _, elapsed := range []int64{1500, 6000, 10500} {
		if !cursor.BeginRound(cfg, 1, 3, elapsed) || cursor.Position != 0 {
			t.Fatal("Opus cursor did not restart")
		}
		cursor.Position = 17
	}
	cfg.Schedule.Mode = "staggered"
	if cursor.BeginRound(cfg, 0, 3, 16000) || cursor.Position != 17 {
		t.Fatal("continuous sending was affected")
	}
	cfg.Schedule.Mode = "alternating"
	if cursor.BeginRound(cfg, 0, 3, 18000) || cursor.Position != 17 {
		t.Fatal("legacy alternating behavior was affected")
	}
}
