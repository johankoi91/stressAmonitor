package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// ImportLegacyPipe accepts a one-time, local memory transfer during an upgrade.
// Regular startup starts with an empty queue. No job or request is written to disk.
func (s *Service) ImportLegacyPipe(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeNamedPipe == 0 || info.Mode().Perm() != 0600 {
		return errors.New("handoff requires a private named pipe")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return s.readLegacy(f)
}

func (s *Service) readLegacy(input io.Reader) error {
	var snapshot []struct {
		LiveReceipt bool
		Job         job
		Manifest    manifest
		Requests    []struct {
			Record   requestRecord
			Exchange exchangeDetail
		}
	}
	if err := json.NewDecoder(input).Decode(&snapshot); err != nil {
		return err
	}
	for _, item := range snapshot {
		j := item.Job
		if j.TargetHost != s.client.Host || (j.State != "pending" && j.State != "done" && j.State != "deleted" && j.State != "cleanable") || (j.State == "done" && j.OK != j.Total) || j.Failed != 0 {
			return fmt.Errorf("cannot import unfinished or mismatched run %s", j.ID)
		}
		e := event{Type: "rtc.task.started", StartedAt: j.Received, TaskID: j.ID, Name: j.Name, FinishedAt: j.Finished, Manifest: item.Manifest}
		fresh, err := s.receiveFrom(e, j.Source)
		if err != nil {
			return err
		}
		if !fresh {
			return errors.New("duplicate handoff receipt")
		}
		t := s.tasks[j.ID]
		if j.RTCTaskID == "" {
			j.RTCTaskID = j.ID
		}
		if j.RunNumber == 0 {
			j.RunNumber = 1
		}
		if j.Created == "" {
			j.Created = j.Received
		}
		if !item.LiveReceipt {
			j.ExpiresAt = time.Time{}
			j.State = "cleanable"
		}
		if j.ReceiptRooms == 0 {
			j.ReceiptRooms = j.Rooms
			j.ReceiptTotal = j.Total
		}
		// Previous workers kept redacted request history, not reusable session credentials.
		j.LeaveMissing = max(j.LeaveMissing, j.OK-j.LeaveOK)
		t.job = j
		if j.Selection != nil {
			if err := t.chooseRooms(j.Selection); err != nil {
				return err
			}
		}
		if j.State == "done" {
			for _, m := range t.members {
				t.succeeded[memberKey(m)] = true
			}
			t.attempt = 1
		}
		for i := range item.Requests {
			rec := item.Requests[i].Record
			if rec.Seq != i+1 || rec.State == "running" {
				return errors.New("inconsistent request history")
			}
			ex := item.Requests[i].Exchange
			rec.exchange = &ex
			s.previews.keep(&ex.Request)
			s.previews.keep(&ex.Response)
			t.history = append(t.history, rec)
			if rec.Attempt > t.attempt {
				t.attempt = rec.Attempt
			}
		}
	}
	for _, t := range s.tasks {
		if t.State == "cleanable" {
			s.closed[t.RTCTaskID] = true
		}
	}
	return nil
}
