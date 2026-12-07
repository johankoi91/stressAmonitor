package scenario

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func (c Config) Indexed() bool { return c.AllocationPolicy == "indexed" }

type PoolMember struct {
	AudioTurn   *int   `json:"audioTurn,omitempty"`
	Group       string `json:"group"`
	NodeID      string `json:"nodeId"`
	UID         uint64 `json:"uid"`
	Publishing  bool   `json:"publishing"`
	AudioSource int    `json:"audioSource"`
}

type PoolChannel struct {
	Index    int          `json:"index"`
	Channel  string       `json:"channel"`
	Capacity int          `json:"capacity"`
	Assigned int          `json:"assigned"`
	Members  []PoolMember `json:"members"`
}

type ChannelPool struct {
	Channels           []PoolChannel `json:"channels"`
	TotalUIDs          int           `json:"totalUids"`
	AssignedUIDs       int           `json:"assignedUids"`
	CoveredChannels    int           `json:"coveredChannels"`
	ChannelMemberships int           `json:"channelMemberships"`
	Issues             []string      `json:"issues"`
}

// ParseChannelIndexes uses zero-based inclusive ranges and rejects duplicates.
func ParseChannelIndexes(text string, channels int) ([]int, error) {
	if channels < 1 || channels > 10000 || len(text) > 60000 || strings.TrimSpace(text) == "" {
		return nil, errors.New("请填写频道 index 范围，例如 0-99 或 0-49,100-149")
	}
	seen := map[int]bool{}
	for _, part := range strings.Split(strings.ReplaceAll(text, "，", ","), ",") {
		bounds := strings.Split(strings.TrimSpace(part), "-")
		if len(bounds) < 1 || len(bounds) > 2 {
			return nil, errors.New("频道 index 范围格式无效，请使用 0-99 或 0-49,100-149")
		}
		parse := func(raw string) (int, error) {
			raw = strings.TrimSpace(raw)
			if raw == "" || strings.IndexFunc(raw, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
				return 0, errors.New("频道 index 必须为非负整数")
			}
			return strconv.Atoi(raw)
		}
		start, err := parse(bounds[0])
		if err != nil {
			return nil, err
		}
		end := start
		if len(bounds) == 2 {
			end, err = parse(bounds[1])
			if err != nil {
				return nil, err
			}
		}
		if start < 0 || end < start || end >= channels {
			return nil, fmt.Errorf("频道 index 范围须在 0～%d 内，且结束 index 不小于起始 index", channels-1)
		}
		for index := start; index <= end; index++ {
			if seen[index] {
				return nil, fmt.Errorf("频道 index %d 在同一机器的范围中重复", index)
			}
			seen[index] = true
		}
	}
	result := make([]int, 0, len(seen))
	for index := range seen {
		result = append(result, index)
	}
	sort.Ints(result)
	return result, nil
}

func FormatChannelIndexes(indexes []int) string {
	if len(indexes) == 0 {
		return ""
	}
	ordered := append([]int(nil), indexes...)
	sort.Ints(ordered)
	var ranges []string
	for i := 0; i < len(ordered); {
		start, end := ordered[i], ordered[i]
		i++
		for i < len(ordered) && ordered[i] == end+1 {
			end = ordered[i]
			i++
		}
		if start == end {
			ranges = append(ranges, strconv.Itoa(start))
		} else {
			ranges = append(ranges, fmt.Sprintf("%d-%d", start, end))
		}
	}
	return strings.Join(ranges, ",")
}

func indexedLayout(c Config, strict bool) (*ChannelPool, error) {
	if c.Channels < 1 || c.Channels > 10000 || c.UsersPerChannel < 1 {
		return nil, errors.New("总频道数须为 1～10000，每频道至少需要 1 个 UID")
	}
	const maxPCU = 3_000_000
	if c.TotalUIDs > maxPCU || c.UsersPerChannel > maxPCU/c.Channels {
		return nil, errors.New("总 PCU 不能超过 3000000")
	}
	if c.TotalUIDs != c.Channels*c.UsersPerChannel {
		return nil, errors.New("总 PCU 必须等于总频道数 × 每频道 UID 数")
	}
	if c.ChannelPrefix != "" || c.ChannelStart < MinChannelNumber || c.ChannelStart > MaxChannelNumber-c.Channels+1 {
		return nil, errors.New("频道号必须为 9 位数字，起始编号及末尾编号须在 100000000～999999999 之间")
	}
	pool := &ChannelPool{TotalUIDs: c.TotalUIDs, Issues: []string{}, Channels: make([]PoolChannel, c.Channels)}
	for index := range pool.Channels {
		pool.Channels[index] = PoolChannel{Index: index, Channel: c.ChannelName(index), Capacity: c.UsersPerChannel, Members: []PoolMember{}}
	}
	issue := func(message string) {
		if len(pool.Issues) < 30 {
			pool.Issues = append(pool.Issues, message)
		}
	}
	if len(c.Allocations) < 1 || len(c.Allocations) > 128 {
		issue("请添加 1～128 台参与任务的机器")
		if len(c.Allocations) > 128 {
			if strict {
				return pool, errors.New(pool.Issues[0])
			}
			return pool, nil
		}
	}
	roles, nodes := map[string]bool{}, map[string]bool{}
	rowsByGroup := map[string]RoleAllocation{}
	materials := c.MaterialFiles()
	for _, row := range c.Allocations {
		label := row.NodeID
		if !ValidID(row.Role) || !ValidID(row.NodeID) || roles[row.Role] || nodes[row.NodeID] {
			issue("分组和执行机器不能重复，且必须选择有效节点")
			continue
		}
		roles[row.Role], nodes[row.NodeID] = true, true
		rowsByGroup[row.Role] = row
		if row.ChannelCount < 1 || row.ChannelCount > c.Channels {
			issue(fmt.Sprintf("节点 %s：进入频道数量须为 1～%d", label, c.Channels))
			continue
		}
		indexes, err := ParseChannelIndexes(row.ChannelIndexes, c.Channels)
		if err != nil {
			issue(fmt.Sprintf("节点 %s：%v", label, err))
			continue
		}
		if len(indexes) != row.ChannelCount {
			issue(fmt.Sprintf("节点 %s：填写 %d 个频道，但 index 范围包含 %d 个", label, row.ChannelCount, len(indexes)))
			continue
		}
		send, receive := count(row.PublishersPerChannel), count(row.ReceiversPerChannel)
		weight := send + receive
		if row.PublishersPerChannel == nil || row.ReceiversPerChannel == nil || send < 0 || receive < 0 || send > 100 || receive > c.UsersPerChannel || weight < 1 || weight > c.UsersPerChannel {
			issue(fmt.Sprintf("节点 %s：每频道发流＋纯观众须为 1～%d 人，发流最多 100 人，两项均不能为负数", label, c.UsersPerChannel))
			continue
		}
		quantity := row.ChannelCount * weight
		if len(row.PublisherAudioFiles) > 0 && len(row.PublisherAudioFiles) != send {
			issue(fmt.Sprintf("节点 %s：请为 %d 位发流 UID 分别选择音频素材", label, send))
		}
		pool.ChannelMemberships += row.ChannelCount
		if row.ProcessCount < 1 || row.ProcessCount > quantity || row.MaxUIDsPerProcess < 1 || row.MaxUIDsPerProcess > 3000 || row.ProcessCount*row.MaxUIDsPerProcess != quantity {
			issue(fmt.Sprintf("节点 %s：%d 个频道需要 %d UID，进程数 × 单进程 UID 数须等于 %d，单进程 UID 数范围为 1～3000", label, row.ChannelCount, quantity, quantity))
		}
		for _, index := range indexes {
			pool.Channels[index].Assigned += weight
		}
		if row.UIDBase == 0 || row.UIDBase > 4294967295 || uint64(weight-1) > 4294967295-row.UIDBase {
			issue(fmt.Sprintf("节点 %s：请填写合法 UID 基值，且末尾 UID 不能超过 4294967295", label))
			continue
		}
		pool.AssignedUIDs += quantity
		for _, index := range indexes {
			channel := &pool.Channels[index]
			for slot := 0; slot < weight && len(channel.Members) < c.UsersPerChannel+1; slot++ {
				publishing := slot < send
				channel.Members = append(channel.Members, PoolMember{Group: row.Role, NodeID: row.NodeID, UID: row.UIDBase + uint64(slot), Publishing: publishing, AudioSource: -1})
			}
		}
	}
	missing, mismatched := 0, 0
	for index := range pool.Channels {
		channel := &pool.Channels[index]
		if channel.Assigned > 0 {
			pool.CoveredChannels++
		} else {
			missing++
		}
		if channel.Assigned != channel.Capacity {
			mismatched++
			if mismatched <= 3 {
				issue(fmt.Sprintf("index %d / 频道 %s：已分配 %d UID，预设 %d", index, channel.Channel, channel.Assigned, channel.Capacity))
			}
		}
		sort.Slice(channel.Members, func(i, j int) bool { return channel.Members[i].UID < channel.Members[j].UID })
		for member := 1; member < len(channel.Members); member++ {
			previous, current := channel.Members[member-1], channel.Members[member]
			if current.UID == previous.UID {
				issue(fmt.Sprintf("index %d / 频道 %s：节点 %s 与 %s 的 UID %d 重复", index, channel.Channel, previous.NodeID, current.NodeID, current.UID))
			}
		}
		source := 0
		for member := range channel.Members {
			if channel.Members[member].Publishing {
				turn := source % 2
				row := rowsByGroup[channel.Members[member].Group]
				ref := c.AudioFiles[source%2]
				if c.Schedule.Mode == "round_robin" {
					turn = source
				}
				slot := int(channel.Members[member].UID - row.UIDBase)
				if len(row.PublisherAudioFiles) > 0 {
					ref = ""
					if slot < len(row.PublisherAudioFiles) {
						ref = row.PublisherAudioFiles[slot]
					}
				}
				if ref == "" {
					issue(fmt.Sprintf("节点 %s：UID %d 尚未选择音频素材", row.NodeID, channel.Members[member].UID))
				}
				for i, file := range materials {
					if file == ref {
						channel.Members[member].AudioSource = i
						break
					}
				}
				channel.Members[member].AudioTurn = &turn
				source++
			}
		}
	}
	if missing > 0 || mismatched > 3 {
		issue(fmt.Sprintf("频道覆盖 %d/%d，其中 %d 个频道未覆盖，%d 个频道人数不匹配", pool.CoveredChannels, c.Channels, missing, mismatched))
	}
	if pool.AssignedUIDs != c.TotalUIDs {
		issue(fmt.Sprintf("已生成 UID %d / 目标 %d，请检查机器配额和 UID 基值", pool.AssignedUIDs, c.TotalUIDs))
	}
	if strict && len(pool.Issues) > 0 {
		return pool, errors.New(pool.Issues[0])
	}
	return pool, nil
}

func PreviewIndexed(c Config) (*ChannelPool, error) { return indexedLayout(c, false) }

func buildIndexed(c Config) (Plan, error) {
	pool, err := indexedLayout(c, true)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{}
	byGroup := map[string]int{}
	for _, row := range c.Allocations {
		host := HostPlan{Host: row.Role, NodeID: row.NodeID, Channels: row.ChannelCount, JoiningChannels: row.ChannelCount, MaxUIDsPerProcess: row.MaxUIDsPerProcess, PublishersPerChannel: count(row.PublishersPerChannel), ReceiversPerChannel: count(row.ReceiversPerChannel), Connections: row.ChannelCount * (count(row.PublishersPerChannel) + count(row.ReceiversPerChannel)), AudioPublishers: row.ChannelCount * count(row.PublishersPerChannel)}
		for index := 0; index < row.ProcessCount; index++ {
			services := 0
			if c.Engine == "go-sdk" {
				services = 1
			}
			host.Processes = append(host.Processes, Process{ID: fmt.Sprintf("%s-%03d", row.Role, index+1), Host: row.Role, Services: services})
		}
		byGroup[row.Role] = len(plan.Hosts)
		plan.Hosts = append(plan.Hosts, host)
		plan.TotalProcesses += row.ProcessCount
		plan.TotalConnections += host.Connections
		plan.AudioPublishers += host.AudioPublishers
	}
	assigned := map[string]int{}
	for _, channel := range pool.Channels {
		entry := ChannelAssignment{Channel: channel.Channel, TotalUIDs: channel.Capacity}
		groups := map[string][]Connection{}
		for _, member := range channel.Members {
			role := 1
			if member.Publishing {
				role = 0
				entry.Publishers++
			}
			groups[member.Group] = append(groups[member.Group], Connection{Channel: channel.Channel, UID: member.UID, Role: role, AudioSource: member.AudioSource, AudioTurn: member.AudioTurn})
		}
		for _, row := range c.Allocations {
			connections := groups[row.Role]
			if len(connections) == 0 {
				continue
			}
			host := &plan.Hosts[byGroup[row.Role]]
			perChannel := len(connections)
			for len(connections) > 0 {
				offset := assigned[row.Role]
				index := offset / host.MaxUIDsPerProcess
				if host.MaxUIDsPerProcess%perChannel == 0 {
					// Keep the existing round-robin assignment for whole channel groups.
					index = (offset / perChannel) % len(host.Processes)
				}
				process := &host.Processes[index]
				n := min(len(connections), host.MaxUIDsPerProcess-len(process.Connections))
				process.ChannelNames = append(process.ChannelNames, channel.Channel)
				process.Connections = append(process.Connections, connections[:n]...)
				assigned[row.Role] += n
				connections = connections[n:]
			}
			entry.Members = append(entry.Members, ChannelMember{Role: row.Role, Node: row.NodeID, Publishers: count(row.PublishersPerChannel), Receivers: count(row.ReceiversPerChannel)})
		}
		plan.ChannelAssignments = append(plan.ChannelAssignments, entry)
	}
	for _, host := range plan.Hosts {
		for _, process := range host.Processes {
			if len(process.Connections) != host.MaxUIDsPerProcess {
				return Plan{}, errors.New("实际进程 UID 数与固定分配数不一致")
			}
		}
	}
	plan.Coverage = &CoverageSummary{Channels: c.Channels, JoinMemberships: pool.ChannelMemberships, TotalUIDs: plan.TotalConnections, Verified: true}
	return plan, nil
}

func (c Config) indexedAudioPeers(channels []string) (map[string][]Connection, error) {
	pool, err := indexedLayout(c, true)
	if err != nil {
		return nil, err
	}
	result := map[string][]Connection{}
	for _, channel := range channels {
		index, err := c.ChannelIndex(channel)
		if err != nil {
			return nil, err
		}
		result[channel] = []Connection{}
		for _, member := range pool.Channels[index].Members {
			if member.Publishing {
				result[channel] = append(result[channel], Connection{Channel: channel, UID: member.UID, Role: 0, AudioSource: member.AudioSource, AudioTurn: member.AudioTurn})
			}
		}
	}
	return result, nil
}

// IndexedDraft translates channel selections only. UID bases require user review.
func IndexedDraft(c Config) (Config, error) {
	if c.Indexed() {
		return c, nil
	}
	plan, err := Build(c)
	if err != nil {
		return Config{}, err
	}
	draft := c.Normalized()
	draft.AllocationPolicy, draft.Distribution = "indexed", ""
	draft.PublisherChannels = [3]int{}
	draft.TotalUIDs = plan.TotalConnections
	draft.UsersPerChannel = plan.TotalConnections / c.Channels
	draft.Allocations = nil
	for _, host := range plan.Hosts {
		channels := map[int][]Connection{}
		for _, process := range host.Processes {
			for _, connection := range process.Connections {
				index, err := c.ChannelIndex(connection.Channel)
				if err != nil {
					return Config{}, err
				}
				channels[index] = append(channels[index], connection)
			}
		}
		indexes := make([]int, 0, len(channels))
		for index := range channels {
			indexes = append(indexes, index)
		}
		sort.Ints(indexes)
		send, receive := 0, 0
		if len(indexes) > 0 {
			for _, connection := range channels[indexes[0]] {
				if connection.AudioSource >= 0 {
					send++
				} else {
					receive++
				}
			}
		}
		row := RoleAllocation{Role: host.Host, NodeID: host.TargetNode(), ChannelCount: len(indexes), ChannelIndexes: FormatChannelIndexes(indexes), PublishersPerChannel: &send, ReceiversPerChannel: &receive, ProcessCount: len(host.Processes), MaxUIDsPerProcess: host.MaxUIDsPerProcess}
		// A single row cannot represent varying roles across its channels. Leave
		// those quotas unset for review instead of copying one channel silently.
		for _, connections := range channels {
			publishers := 0
			for _, connection := range connections {
				if connection.AudioSource >= 0 {
					publishers++
				}
			}
			if publishers != send || len(connections)-publishers != receive {
				row.PublishersPerChannel, row.ReceiversPerChannel = nil, nil
				break
			}
		}
		draft.Allocations = append(draft.Allocations, row)
	}
	return draft, nil
}
