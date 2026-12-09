package worker

import (
	"testing"
	"time"
)

func TestQualityCountsStreamsAndActualIntervals(t *testing.T) {
	q := NewQualityCollector()
	s := new(SenderObservation)
	a, b := new(StreamObservation), new(StreamObservation)
	start := time.Unix(0, 0)
	q.Join("room")
	q.Publish("room", s)
	q.Publish("room", s)
	q.Subscribe(a)
	q.Subscribe(a)
	q.Local(s, start, 40, 1)
	q.Local(s, start.Add(2*time.Second), 40, 1)
	q.Local(s, start.Add(3*time.Second), 60, 7)
	q.Local(s, start.Add(time.Minute), 60, 7)
	q.Remote(a, start, 40, 3, 200, 5)
	q.Remote(a, start.Add(time.Second), 40, 9, 400, 8)
	q.Remote(b, start, 0, 0, 0, 0)
	q.Remote(b, start.Add(time.Second), 40, 1, 200, 2)
	before := q.Snapshot(false)
	q.Remote(a, start.Add(2*time.Second), 40, 4, 400, 1)
	after := q.Snapshot(true)
	if after.Published["room"] != 1 || after.Subscribed != 1 || after.SendKbpsMS != 140000 || after.UpMS != 3000 || after.UpSum != 9000 {
		t.Fatal(after)
	}
	if before.Delay[400] != 1 || after.Delay[400] != 2 || after.Covered != 2 || after.FrozenSum != 3 || after.FrozenStreams != 2 || after.DownMS != 3000 || after.DownSum != 14000 {
		t.Fatal(before, after)
	}
}
