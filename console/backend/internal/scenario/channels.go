package scenario

import (
	"errors"
	"regexp"
	"strconv"
)

const (
	MinChannelNumber = 100000000
	MaxChannelNumber = 999999999
)

var channelNumberRE = regexp.MustCompile(`^[1-9][0-9]{8}$`)

func (c Config) ChannelName(index int) string {
	return strconv.Itoa(c.ChannelStart + index)
}

// ChannelIndex accepts only nine-digit channel numbers belonging to this task.
func (c Config) ChannelIndex(name string) (int, error) {
	if !channelNumberRE.MatchString(name) {
		return 0, errors.New("频道号必须为 9 位数字，范围为 100000000～999999999")
	}
	number, err := strconv.Atoi(name)
	if err != nil {
		return 0, err
	}
	index := number - c.ChannelStart
	if index < 0 || index >= c.Channels {
		return 0, errors.New("频道不属于当前任务")
	}
	return index, nil
}
