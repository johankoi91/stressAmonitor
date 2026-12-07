package scenario

import (
	"reflect"
	"strings"
	"testing"
)

func indexedExample() Config {
	c := Defaults()
	c.AllocationPolicy, c.ChannelStart = "indexed", 100001000
	c.Channels, c.UsersPerChannel, c.TotalUIDs = 200, 5, 1000
	c.Allocations = []RoleAllocation{
		{Role: "A", NodeID: "A", ChannelCount: 200, ChannelIndexes: "0-199", UIDBase: 100000, PublishersPerChannel: intPtr(0), ReceiversPerChannel: intPtr(2), ProcessCount: 20, MaxUIDsPerProcess: 20},
		{Role: "B", NodeID: "B", ChannelCount: 200, ChannelIndexes: "0-199", UIDBase: 110000, PublishersPerChannel: intPtr(1), ReceiversPerChannel: intPtr(0), ProcessCount: 10, MaxUIDsPerProcess: 20},
		{Role: "C", NodeID: "C", ChannelCount: 100, ChannelIndexes: "0-99", UIDBase: 200000, PublishersPerChannel: intPtr(1), ReceiversPerChannel: intPtr(1), ProcessCount: 10, MaxUIDsPerProcess: 20},
		{Role: "D", NodeID: "D", ChannelCount: 100, ChannelIndexes: "100-199", UIDBase: 300000, PublishersPerChannel: intPtr(1), ReceiversPerChannel: intPtr(1), ProcessCount: 10, MaxUIDsPerProcess: 20},
	}
	return c
}

func TestIndexedChannelsUIDsAndAudioPeers(t *testing.T) {
	c := indexedExample()
	if !c.Normalized().Indexed() {
		t.Fatal("normalization changed the indexed policy")
	}
	plan, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	if plan.TotalConnections != 1000 || plan.AudioPublishers != 400 || plan.TotalProcesses != 50 {
		t.Fatalf("incorrect totals: %+v", plan.Coverage)
	}
	global := map[string]bool{}
	uniqueUIDs := map[uint64]bool{}
	channelUsers, sources := map[string]int{}, map[string]map[int]bool{}
	for _, host := range plan.Hosts {
		if host.PublishingChannels != 0 {
			t.Fatal("indexed plan assigned a channel creator")
		}
		for _, process := range host.Processes {
			if len(process.Connections) != host.MaxUIDsPerProcess {
				t.Fatal("fixed process UID allocation changed")
			}
			localChannels := map[string]bool{}
			for _, connection := range process.Connections {
				key := Key(connection.Channel, connection.UID)
				if global[key] {
					t.Fatal("UID reused within a channel")
				}
				global[key] = true
				uniqueUIDs[connection.UID] = true
				channelUsers[connection.Channel]++
				localChannels[connection.Channel] = true
				if connection.AudioSource >= 0 {
					if sources[connection.Channel] == nil {
						sources[connection.Channel] = map[int]bool{}
					}
					sources[connection.Channel][connection.AudioSource] = true
				}
			}
			if len(localChannels) != len(process.ChannelNames) {
				t.Fatal("process channel list does not match connections")
			}
			peers, err := c.AudioPeerIndex(process.ChannelNames)
			if err != nil {
				t.Fatal(err)
			}
			for _, channel := range process.ChannelNames {
				if len(peers[channel]) != 2 || peers[channel][0].AudioSource == peers[channel][1].AudioSource {
					t.Fatal("cross-node publishers did not receive distinct audio sources")
				}
			}
		}
	}
	if len(global) != 1000 || len(channelUsers) != 200 || len(uniqueUIDs) != 7 {
		t.Fatal("pool size is incorrect")
	}
	for channel, count := range channelUsers {
		if count != 5 || !sources[channel][0] || !sources[channel][1] {
			t.Fatal("channel population or sources are incomplete")
		}
	}
	pool, err := PreviewIndexed(c)
	if err != nil || len(pool.Issues) != 0 || pool.ChannelMemberships != 600 {
		t.Fatal("incorrect pool preview", err)
	}
	first := pool.Channels[0].Members
	if first[0].UID != 100000 || first[1].UID != 100001 || first[2].UID != 110000 || first[3].UID != 200000 || first[4].UID != 200001 {
		t.Fatal("UID bases did not produce the specified sequential values")
	}
	for _, channel := range pool.Channels {
		if channel.Members[0].UID != 100000 || channel.Members[1].UID != 100001 || channel.Members[2].UID != 110000 {
			t.Fatal("UID base changed between channels")
		}
	}
	if pool.Channels[1].Members[3].UID != 200000 || pool.Channels[199].Members[3].UID != 300000 {
		t.Fatal("UID generation depended on channel index or selected-channel ordinal")
	}
	copy := c
	copy.Allocations = append([]RoleAllocation(nil), c.Allocations...)
	copy.Allocations[0].NodeID = "renamed-node-id"
	other, err := PreviewIndexed(copy)
	if err != nil || other.Channels[0].Members[0].UID != first[0].UID {
		t.Fatal("UID generation depended on a node name")
	}
}

func TestIndexedRanges(t *testing.T) {
	indexes, err := ParseChannelIndexes("100-149,0-49", 200)
	if err != nil || len(indexes) != 100 || indexes[0] != 0 || indexes[99] != 149 || FormatChannelIndexes(indexes) != "0-49,100-149" {
		t.Fatal("incorrect multi-range parsing", err)
	}
	for _, text := range []string{"", "-1", "0-200", "8-7", "0-2,2-4", "0-", "1,,2", "+1", "１"} {
		if _, err := ParseChannelIndexes(text, 200); err == nil {
			t.Fatalf("invalid index accepted: %q", text)
		}
	}
}

func TestIndexedPartialPoolAndValidation(t *testing.T) {
	c := indexedExample()
	c.Allocations = nil
	pool, err := PreviewIndexed(c)
	if err != nil || len(pool.Channels) != 200 || pool.AssignedUIDs != 0 || pool.Channels[0].Capacity != 5 || len(pool.Issues) == 0 {
		t.Fatal("global pool was unavailable before allocating machines", err)
	}
	for name, change := range map[string]func(*Config){
		"zero channels":                  func(c *Config) { c.Allocations[0].ChannelCount = 0 },
		"range count":                    func(c *Config) { c.Allocations[2].ChannelIndexes = "0-49" },
		"duplicate index":                func(c *Config) { c.Allocations[2].ChannelIndexes = "0-99,50" },
		"UID missing":                    func(c *Config) { c.Allocations[0].UIDBase = 0 },
		"UID overflow":                   func(c *Config) { c.Allocations[0].UIDBase = 4294967295 },
		"UID collision":                  func(c *Config) { c.Allocations[1].UIDBase = 100001 },
		"process quota":                  func(c *Config) { c.Allocations[0].ProcessCount = 19 },
		"overfill despite correct total": func(c *Config) { c.Allocations[3].ChannelIndexes = "0-99" },
	} {
		t.Run(name, func(t *testing.T) {
			c := indexedExample()
			change(&c)
			pool, err := PreviewIndexed(c)
			if err != nil || len(pool.Channels) != 200 || len(pool.Issues) == 0 {
				t.Fatal("partial preview lost the pool or omitted errors", err)
			}
			if _, err := Build(c); err == nil {
				t.Fatal("invalid allocation accepted")
			}
		})
	}
}

func TestIndexedUIDReuseInSeparateChannelsAndUpperBoundary(t *testing.T) {
	c := indexedExample()
	c.Allocations[3].UIDBase = c.Allocations[2].UIDBase
	if _, err := Build(c); err != nil {
		t.Fatal("disjoint channels cannot conflict on UID", err)
	}
	c.Allocations[0].UIDBase = 4294967294
	pool, err := PreviewIndexed(c)
	if err != nil || len(pool.Issues) != 0 {
		t.Fatal("UID limit must use per-channel users, not the node's total connections", err)
	}
	for _, channel := range pool.Channels {
		last := len(channel.Members) - 1
		if channel.Members[last-1].UID != 4294967294 || channel.Members[last].UID != 4294967295 {
			t.Fatal("UID upper boundary did not reset in every channel")
		}
	}
}

func TestIndexedDraftPreservesLegacyChannelSelection(t *testing.T) {
	old := membershipExample()
	before, err := Build(old)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := IndexedDraft(old)
	if err != nil || !draft.Indexed() {
		t.Fatal(err)
	}
	for i, host := range before.Hosts {
		want := map[int]bool{}
		for _, process := range host.Processes {
			for _, channel := range process.ChannelNames {
				index, _ := old.ChannelIndex(channel)
				want[index] = true
			}
		}
		indexes, err := ParseChannelIndexes(draft.Allocations[i].ChannelIndexes, draft.Channels)
		got := map[int]bool{}
		for _, index := range indexes {
			got[index] = true
		}
		if err != nil || !reflect.DeepEqual(want, got) || draft.Allocations[i].ChannelCount != len(want) || draft.Allocations[i].UIDBase != 0 {
			t.Fatal("legacy selection changed or a UID base was silently assigned", err)
		}
	}
	if old.AllocationPolicy != "membership" {
		t.Fatal("draft conversion mutated saved config")
	}
	if _, err := Build(draft); err == nil || !strings.Contains(err.Error(), "UID 基值") {
		t.Fatal("unreviewed UID draft was executable", err)
	}
}

func TestIndexedDraftRequiresReviewForMixedLegacyRoles(t *testing.T) {
	c := Defaults()
	c.Distribution, c.Channels = "distributed", 3
	c.PublisherChannels = [3]int{1, 1, 1}
	c.Allocations = []RoleAllocation{
		{Role: "A", NodeID: "A", ProcessCount: 1, MaxUIDsPerProcess: 5},
		{Role: "B", NodeID: "B", ProcessCount: 1, MaxUIDsPerProcess: 5},
		{Role: "C", NodeID: "C", ProcessCount: 1, MaxUIDsPerProcess: 5},
	}
	draft, err := IndexedDraft(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range draft.Allocations {
		if row.ChannelCount != 3 || row.PublishersPerChannel != nil || row.ReceiversPerChannel != nil || row.UIDBase != 0 {
			t.Fatal("mixed roles were silently converted to uniform quotas")
		}
	}
}

func TestIndexedSingleChannelThousandViewers(t *testing.T) {
	c := indexedExample()
	c.Schedule.Mode = "staggered"
	c.AudioFiles = [2]string{}
	c.Channels, c.UsersPerChannel, c.TotalUIDs = 1, 1000, 1000
	c.Allocations = c.Allocations[:2]
	for i := range c.Allocations {
		row := &c.Allocations[i]
		row.ChannelIndexes, row.ChannelCount = "0", 1
		row.PublishersPerChannel, row.ReceiversPerChannel = intPtr(0), intPtr(500)
		row.ProcessCount, row.MaxUIDsPerProcess = 1, 500
	}
	plan, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	if plan.TotalConnections != 1000 || plan.AudioPublishers != 0 || len(plan.Hosts) != 2 {
		t.Fatalf("unexpected audience plan: %d connections, %d publishers, %d hosts", plan.TotalConnections, plan.AudioPublishers, len(plan.Hosts))
	}
	seen := map[uint64]bool{}
	for _, host := range plan.Hosts {
		if len(host.Processes) != 1 || len(host.Processes[0].Connections) != 500 {
			t.Fatalf("expected one 500-connection process on %s", host.Host)
		}
		for _, user := range host.Processes[0].Connections {
			if user.AudioSource >= 0 || user.Role != 1 || user.Channel != c.ChannelName(0) || seen[user.UID] {
				t.Fatalf("invalid audience assignment: %+v", user)
			}
			seen[user.UID] = true
		}
	}
}

func TestIndexedRoundRobinLargeAudienceOnlyChannel(t *testing.T) {
	c := indexedExample()
	c.Schedule.Mode = "round_robin"
	c.AudioFiles = [2]string{}
	c.Channels, c.UsersPerChannel, c.TotalUIDs = 1, 4000, 4000
	c.Allocations = []RoleAllocation{{
		Role: "A", NodeID: "A", ChannelCount: 1, ChannelIndexes: "0", UIDBase: 100000,
		PublishersPerChannel: intPtr(0), ReceiversPerChannel: intPtr(4000),
		ProcessCount: 2, MaxUIDsPerProcess: 2000,
	}}
	plan, err := Build(c)
	if err != nil {
		t.Fatal(err)
	}
	if plan.TotalConnections != 4000 || plan.AudioPublishers != 0 || plan.TotalProcesses != 2 {
		t.Fatalf("got %d connections, %d publishers, %d processes", plan.TotalConnections, plan.AudioPublishers, plan.TotalProcesses)
	}
	peers, err := c.AudioPeerIndex([]string{c.ChannelName(0)})
	if err != nil {
		t.Fatal(err)
	}
	if channelPeers, ok := peers[c.ChannelName(0)]; !ok || len(channelPeers) != 0 {
		t.Fatal("audience-only channel should have an empty speaker list")
	}
}

func TestIndexedSplitChannelAcrossProcesses(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		channels, perProcess int
	}{
		{"single channel", 1, 100},
		{"process spans two channels", 2, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := indexedExample()
			c.Channels, c.UsersPerChannel, c.TotalUIDs = tc.channels, 1000, tc.channels*1000
			c.Schedule.Mode = "round_robin"
			for i, quota := range []int{300, 300, 200, 200} {
				row := &c.Allocations[i]
				publishers := 0
				if i == 0 {
					publishers = 1
				}
				row.ChannelCount, row.ChannelIndexes = tc.channels, "0"
				if tc.channels == 2 {
					row.ChannelIndexes = "0-1"
				}
				row.PublishersPerChannel, row.ReceiversPerChannel = intPtr(publishers), intPtr(quota-publishers)
				row.ProcessCount, row.MaxUIDsPerProcess = quota*tc.channels/tc.perProcess, tc.perProcess
			}
			pool, err := PreviewIndexed(c)
			if err != nil || len(pool.Issues) != 0 {
				t.Fatalf("preview: %v, %+v", err, pool)
			}
			plan, err := Build(c)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]bool{}
			for _, ch := range pool.Channels {
				for _, m := range ch.Members {
					want[Key(ch.Channel, m.UID)] = m.Publishing
				}
			}
			if len(want) != c.TotalUIDs || plan.TotalProcesses != c.TotalUIDs/tc.perProcess {
				t.Fatal("incorrect plan totals")
			}
			for _, h := range plan.Hosts {
				for _, p := range h.Processes {
					if len(p.Connections) != tc.perProcess {
						t.Fatalf("process %s has %d connections", p.ID, len(p.Connections))
					}
					channels := map[string]bool{}
					for _, u := range p.Connections {
						k := Key(u.Channel, u.UID)
						pub, ok := want[k]
						if !ok || pub != (u.AudioSource >= 0) {
							t.Fatalf("misassigned connection: %+v", u)
						}
						delete(want, k)
						channels[u.Channel] = true
					}
					for _, ch := range p.ChannelNames {
						if !channels[ch] {
							t.Fatalf("unexpected channel %s in %s", ch, p.ID)
						}
						delete(channels, ch)
					}
					if len(channels) != 0 {
						t.Fatalf("missing channels in %s", p.ID)
					}
				}
			}
			if len(want) != 0 {
				t.Fatal("missing UIDs")
			}
		})
	}
}
