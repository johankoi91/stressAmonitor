package scenario

import (
	"strconv"
	"testing"
)

func TestChannelNumbersAcrossAllocationModes(t *testing.T) {
	distributed := Defaults()
	distributed.Distribution = "distributed"
	distributed = distributed.Normalized()
	for i := range distributed.Allocations {
		distributed.Allocations[i].ProcessCount = 2
		distributed.Allocations[i].MaxUIDsPerProcess = 300
	}
	for name, config := range map[string]Config{
		"legacy": Defaults(), "distributed": distributed,
		"flexible": flexibleConfig(4), "coverage": coverageExample(),
		"membership": membershipExample(),
	} {
		for _, upper := range []bool{false, true} {
			t.Run(name+"/upper="+strconv.FormatBool(upper), func(t *testing.T) {
				c := config
				if upper {
					c.ChannelStart = MaxChannelNumber - c.Channels + 1
				}
				plan, err := Build(c)
				if err != nil {
					t.Fatal(err)
				}
				seen := map[string]bool{}
				for _, host := range plan.Hosts {
					for _, process := range host.Processes {
						for _, connection := range process.Connections {
							number, err := strconv.Atoi(connection.Channel)
							if err != nil || len(connection.Channel) != 9 || number < MinChannelNumber || number > MaxChannelNumber {
								t.Fatalf("invalid channel %q", connection.Channel)
							}
							seen[connection.Channel] = true
						}
						if _, err := c.AudioPeerIndex(process.ChannelNames); err != nil {
							t.Fatalf("audio subscription lookup: %v", err)
						}
					}
				}
				if len(seen) != c.Channels || !seen[strconv.Itoa(c.ChannelStart)] || !seen[strconv.Itoa(c.ChannelStart+c.Channels-1)] {
					t.Fatal("channel range is incomplete")
				}
			})
		}
	}
}

func TestRejectInvalidChannelRanges(t *testing.T) {
	for _, start := range []int{-1, 0, 99999999, 999999801, 1000000000} {
		c := Defaults() // 200 channels; the last valid start is 999999800.
		c.ChannelStart = start
		if _, err := Build(c); err == nil {
			t.Fatalf("accepted invalid channel start %d", start)
		}
	}
	c := Defaults()
	c.ChannelPrefix = "lixun"
	if _, err := Build(c); err == nil {
		t.Fatal("accepted channel prefix")
	}
}

func TestAudioLookupRejectsInvalidChannelNames(t *testing.T) {
	for _, c := range []Config{Defaults(), coverageExample(), membershipExample()} {
		for _, name := range []string{"", "99999999", "1000000000", "lixun_1000", "+100000000", "10000000a", "１００００００００", "000000001", "100000200", "100000000\n"} {
			if _, err := c.AudioPeerIndex([]string{name}); err == nil {
				t.Fatalf("accepted invalid or foreign channel %q", name)
			}
		}
	}
}
