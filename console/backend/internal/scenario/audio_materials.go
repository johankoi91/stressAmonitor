package scenario

func (c Config) AudioActive(turn, speakers int, elapsedMS int64) bool {
	if c.Schedule.Mode == "round_robin" && elapsedMS >= int64(c.DurationSec)*1000 {
		return false
	}
	return c.Schedule.ActiveTurn(turn, speakers, elapsedMS)
}

// Prepare and drain the track inside the silent handoff gap without advancing
// material, so SDK state changes do not clip either end of an utterance.
func (c Config) AudioTrackActive(turn, speakers int, elapsedMS int64) bool {
	if c.Schedule.Mode == "round_robin" && elapsedMS >= int64(c.DurationSec)*1000 {
		return false
	}
	if c.AudioActive(turn, speakers, elapsedMS) {
		return true
	}
	if c.Schedule.Mode != "round_robin" {
		return false
	}
	padding := min(int64(200), c.Schedule.GapMS/2)
	return c.AudioActive(turn, speakers, elapsedMS+padding) || c.AudioActive(turn, speakers, elapsedMS-padding)
}

// AudioSource identifies a material. AudioTurn independently selects the
// original two-slot sending schedule, so choosing a file never changes turns.
func (c Connection) ScheduleSource() int {
	if c.AudioTurn != nil {
		return *c.AudioTurn
	}
	return c.AudioSource
}

func (c Config) CustomAudio() bool {
	if !c.Indexed() {
		return false
	}
	for _, row := range c.Allocations {
		if len(row.PublisherAudioFiles) > 0 {
			return true
		}
	}
	return false
}

// An explicitly receive-only indexed plan never needs local audio material.
func (c Config) audienceOnly() bool {
	if !c.Indexed() || len(c.Allocations) == 0 {
		return false
	}
	for _, row := range c.Allocations {
		if row.PublishersPerChannel == nil || *row.PublishersPerChannel != 0 {
			return false
		}
	}
	return true
}

func (c Config) MaterialFiles() []string {
	if c.audienceOnly() {
		return nil
	}
	if !c.CustomAudio() {
		return append([]string(nil), c.AudioFiles[:]...)
	}
	refs := []string{}
	add := func(ref string) {
		for _, existing := range refs {
			if existing == ref {
				return
			}
		}
		refs = append(refs, ref)
	}
	for _, row := range c.Allocations {
		if count(row.PublishersPerChannel) > 0 && len(row.PublisherAudioFiles) == 0 {
			for _, ref := range c.AudioFiles {
				add(ref)
			}
			break
		}
	}
	for _, row := range c.Allocations {
		for _, ref := range row.PublisherAudioFiles {
			add(ref)
		}
	}
	return refs
}

// MapAudioFiles copies allocation slices before replacing asset references.
func (c Config) MapAudioFiles(resolve func(string) string) Config {
	for i, ref := range c.AudioFiles {
		c.AudioFiles[i] = resolve(ref)
	}
	c.Allocations = append([]RoleAllocation(nil), c.Allocations...)
	for i, row := range c.Allocations {
		c.Allocations[i].PublisherAudioFiles = append([]string(nil), row.PublisherAudioFiles...)
		for n, ref := range row.PublisherAudioFiles {
			c.Allocations[i].PublisherAudioFiles[n] = resolve(ref)
		}
	}
	return c
}
