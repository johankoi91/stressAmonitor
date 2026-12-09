package control

import (
	"sort"
	"time"

	"rtcstress/internal/worker"
)

type incidentKey struct {
	host, process, channel string
	uid                    uint64
	since                  time.Time
}
type reportEvidence struct {
	processes     map[string]worker.Event
	interruptions map[incidentKey]ConnectionIssue
}
type audioReport struct {
	SendKbps           *float64          `json:"sendKbps"`
	UpLoss             *float64          `json:"upLoss"`
	DownLoss           *float64          `json:"downLoss"`
	DelayP95           *int              `json:"delayP95"`
	Frozen             *float64          `json:"frozen"`
	Expected           int               `json:"expected"`
	Subscribed         int               `json:"subscribed"`
	Covered            int               `json:"covered"`
	FinalProcesses     int               `json:"finalProcesses"`
	PlannedProcesses   int               `json:"plannedProcesses"`
	ReportingProcesses int               `json:"reportingProcesses"`
	Incidents          []ConnectionIssue `json:"incidents"`
}

func (e *reportEvidence) observe(v worker.Event) {
	if v.Quality == nil {
		return
	}
	if e.processes == nil {
		e.processes = make(map[string]worker.Event)
	}
	key := v.Host + "/" + v.Process
	prior, ok := e.processes[key]
	if !ok || v.At.After(prior.At) || (v.At.Equal(prior.At) && v.Quality.Final) {
		e.processes[key] = v
	}
}
func (e *reportEvidence) incident(row ConnectionIssue) {
	if len(row.Steps) == 0 {
		return
	} // only post-join SDK callbacks open an incident
	if e.interruptions == nil {
		e.interruptions = map[incidentKey]ConnectionIssue{}
	}
	key := incidentKey{row.Node, row.Process, row.Channel, row.UID, row.Since.UTC()}
	old, ok := e.interruptions[key]
	if !ok || row.At.After(old.At) {
		e.interruptions[key] = row
	}
}
func ratio(sum, weight int64) *float64 {
	if weight <= 0 {
		return nil
	}
	v := float64(sum) / float64(weight)
	return &v
}
func (e *reportEvidence) summarize(duration time.Duration, planned int) audioReport {
	r := audioReport{PlannedProcesses: planned, ReportingProcesses: len(e.processes), Incidents: []ConnectionIssue{}}
	var merged worker.QualityTotals
	histogram := map[int]int64{}
	joined, published := map[string]int{}, map[string]int{}
	for _, ev := range e.processes {
		q := ev.Quality
		if q.Final {
			r.FinalProcesses++
		}
		for channel, n := range q.Joined {
			joined[channel] += n
		}
		for channel, n := range q.Published {
			published[channel] += n
		}
		for ms, n := range q.Delay {
			histogram[ms] += n
		}
		r.Covered += q.Covered
		r.Subscribed += q.Subscribed
		merged.UpSum += q.UpSum
		merged.UpMS += q.UpMS
		merged.DownSum += q.DownSum
		merged.DownMS += q.DownMS
		merged.FrozenSum += q.FrozenSum
		merged.FrozenStreams += q.FrozenStreams
		merged.SendKbpsMS += q.SendKbpsMS
		merged.SendMS += q.SendMS
	}
	for channel, n := range published {
		// All joined participants auto-subscribe to each published peer except themselves.
		r.Expected += n * max(0, joined[channel]-1)
	}
	r.UpLoss = ratio(merged.UpSum, merged.UpMS)
	r.DownLoss = ratio(merged.DownSum, merged.DownMS)
	r.Frozen = ratio(merged.FrozenSum, int64(merged.FrozenStreams))
	if merged.SendMS > 0 {
		r.SendKbps = ratio(merged.SendKbpsMS, duration.Milliseconds())
	}
	var samples int64
	keys := make([]int, 0, len(histogram))
	for ms, n := range histogram {
		if n > 0 {
			samples += n
			keys = append(keys, ms)
		}
	}
	sort.Ints(keys)
	rank := (samples*95 + 99) / 100
	for _, ms := range keys {
		rank -= histogram[ms]
		if rank <= 0 {
			r.DelayP95 = &ms
			break
		}
	}
	for _, row := range e.interruptions {
		r.Incidents = append(r.Incidents, row)
	}
	sort.Slice(r.Incidents, func(i, j int) bool {
		a, b := r.Incidents[i], r.Incidents[j]
		if !a.Since.Equal(b.Since) {
			return a.Since.After(b.Since)
		}
		if a.Channel != b.Channel {
			return a.Channel < b.Channel
		}
		return a.UID < b.UID
	})
	return r
}
