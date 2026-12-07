package worker

import "rtcstress/internal/scenario"

// AudioMaterialCursor tracks a byte offset for PCM or a packet index for Opus.
// Only the start of a new speaking round rewinds round-robin material.
type AudioMaterialCursor struct {
	Position int
	round    int64
	started  bool
}

func (c *AudioMaterialCursor) BeginRound(config scenario.Config, turn, speakers int, elapsedMS int64) bool {
	if config.Schedule.Mode != "round_robin" || !config.AudioActive(turn, speakers, elapsedMS) {
		return false
	}
	round := elapsedMS / (int64(speakers) * (config.Schedule.WindowMS + config.Schedule.GapMS))
	if c.started && c.round == round {
		return false
	}
	c.Position, c.round, c.started = 0, round, true
	return true
}
