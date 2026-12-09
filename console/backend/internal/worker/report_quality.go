package worker

import (
	"maps"
	"sync"
	"time"
)

// QualityTotals is a cumulative process snapshot. A later snapshot supersedes an
// earlier one, including after an Agent reconnect. Only the final histogram is merged.
type QualityTotals struct {
	Joined                       map[string]int `json:"joined,omitempty"`
	Published                    map[string]int `json:"published,omitempty"`
	Subscribed                   int            `json:"subscribed"`
	Covered                      int            `json:"covered"`
	FrozenStreams                int            `json:"frozenStreams"`
	FrozenSum                    int64          `json:"frozenSum"`
	Delay                        map[int]int64  `json:"delay,omitempty"`
	SendKbpsMS                   int64          `json:"sendKbpsMs"`
	SendMS                       int64          `json:"sendMs"`
	UpSum, UpMS, DownSum, DownMS int64
	Final                        bool `json:"final,omitempty"`
}

type QualityCollector struct {
	mu     sync.Mutex
	totals QualityTotals
}
type SenderObservation struct {
	last      time.Time
	published bool
}
type StreamObservation struct {
	last                           time.Time
	covered, subscribed, hasFrozen bool
	frozen                         int
}

func NewQualityCollector() *QualityCollector {
	return &QualityCollector{totals: QualityTotals{Joined: map[string]int{}, Published: map[string]int{}, Delay: map[int]int64{}}}
}
func (q *QualityCollector) Join(channel string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.totals.Joined[channel]++
}
func (q *QualityCollector) Publish(channel string, sender *SenderObservation) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !sender.published {
		sender.published = true
		q.totals.Published[channel]++
	}
}
func (q *QualityCollector) Subscribe(stream *StreamObservation) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !stream.subscribed {
		stream.subscribed = true
		q.totals.Subscribed++
	}
}

// SDK audio stats describe the preceding interval. Start with a baseline;
// don't extend a single report over a long gap in callbacks.
func interval(previous *time.Time, now time.Time) int64 {
	elapsed := now.Sub(*previous)
	first := previous.IsZero()
	*previous = now
	if first || elapsed <= 0 || elapsed > 5*time.Second {
		return 0
	}
	return elapsed.Milliseconds()
}
func (q *QualityCollector) Local(s *SenderObservation, now time.Time, kbps, loss int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	ms := interval(&s.last, now)
	if kbps < 0 {
		return
	}
	q.totals.SendMS += ms
	q.totals.SendKbpsMS += int64(kbps) * ms
	if kbps > 0 && loss >= 0 && loss <= 100 {
		q.totals.UpSum += int64(loss) * ms
		q.totals.UpMS += ms
	}
}
func (q *QualityCollector) Remote(s *StreamObservation, now time.Time, kbps, loss, delay, frozen int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	ms := interval(&s.last, now)
	if kbps <= 0 && loss <= 0 {
		return
	}
	if !s.covered {
		s.covered = true
		q.totals.Covered++
	}
	if loss >= 0 && loss <= 100 {
		q.totals.DownSum += int64(loss) * ms
		q.totals.DownMS += ms
	}
	if delay >= 0 {
		q.totals.Delay[delay]++
	}
	if frozen >= 0 && frozen <= 100 {
		if !s.hasFrozen {
			s.hasFrozen = true
			q.totals.FrozenStreams++
		}
		q.totals.FrozenSum += int64(frozen - s.frozen)
		s.frozen = frozen
	}
}
func (q *QualityCollector) Snapshot(final bool) *QualityTotals {
	q.mu.Lock()
	defer q.mu.Unlock()
	v := q.totals
	v.Joined = maps.Clone(v.Joined)
	v.Published = maps.Clone(v.Published)
	v.Delay = maps.Clone(v.Delay)
	v.Final = final
	return &v
}
