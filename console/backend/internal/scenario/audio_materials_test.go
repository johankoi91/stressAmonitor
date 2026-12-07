package scenario

import (
	"reflect"
	"testing"
)

func TestIndexedSelectsMaterialsPerPublisherAndKeepsTurns(t *testing.T) {
	c := indexedExample()
	c.Allocations[1].PublisherAudioFiles = []string{"one.opus"}
	c.Allocations[2].PublisherAudioFiles = []string{"two.opus"}
	c.Allocations[3].PublisherAudioFiles = []string{"three.opus"}
	plan, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c.MaterialFiles(), []string{"one.opus", "two.opus", "three.opus"}) {
		t.Fatal(c.MaterialFiles())
	}
	for _, host := range plan.Hosts {
		for _, p := range host.Processes {
			for _, u := range p.Connections {
				if u.AudioSource < 0 {
					continue
				}
				want := map[string]int{"B": 0, "C": 1, "D": 2}[host.Host]
				if u.AudioSource != want {
					t.Fatal("selected material ignored", host.Host, u)
				}
				if host.Host == "D" && u.ScheduleSource() != 1 {
					t.Fatal("third material changed the speaker's turn")
				}
			}
		}
	}
	peers, err := c.AudioPeerIndex([]string{c.ChannelName(199)})
	if err != nil || peers[c.ChannelName(199)][1].AudioSource != 2 {
		t.Fatal("remote fingerprint index lost selected material", err)
	}
	mapped := c.MapAudioFiles(func(ref string) string { return "/cache/" + ref })
	if c.Allocations[3].PublisherAudioFiles[0] != "three.opus" || mapped.Allocations[3].PublisherAudioFiles[0] != "/cache/three.opus" {
		t.Fatal("path resolution mutated saved allocations")
	}
	for i := 1; i < 4; i++ {
		c.Allocations[i].PublisherAudioFiles = []string{"shared.opus"}
	}
	if _, err := Build(c); err != nil || len(c.MaterialFiles()) != 1 {
		t.Fatal("same file cannot be selected for multiple UIDs", err)
	}
	c.Allocations[1].PublisherAudioFiles = []string{"one.opus", "two.opus"}
	if _, err := Build(c); err == nil {
		t.Fatal("publisher/material count mismatch accepted")
	}
}
