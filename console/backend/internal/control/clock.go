package control

import (
	"context"
	"fmt"
	"math"
	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"strconv"
	"time"
)

func (h *Hub) clockSample(ctx context.Context, node string) (time.Duration, time.Duration, error) {
	id := "clock-" + strconv.FormatUint(h.ids.Add(1), 10)
	response := make(chan wire.Frame, 1)
	h.mu.Lock()
	h.pending[id] = rpcWait{node: node, result: response}
	h.mu.Unlock()
	defer func() { h.mu.Lock(); delete(h.pending, id); h.mu.Unlock() }()
	start := time.Now()
	if err := h.send(node, wire.Frame{Type: "clock", RequestID: id}); err != nil {
		return 0, 0, err
	}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case frame := <-response:
		elapsed := time.Since(start)
		if frame.ClockAt == nil || frame.Error != "" {
			return 0, 0, fmt.Errorf("节点 %s 未返回有效时钟", node)
		}
		return frame.ClockAt.Sub(start.Add(elapsed / 2)), elapsed, nil
	case <-ctx.Done():
		return 0, 0, ctx.Err()
	case <-timer.C:
		return 0, 0, fmt.Errorf("节点 %s 时钟检查超时，请确认节点版本", node)
	}
}

func (t *ClusterTransport) CheckClock(ctx context.Context, host scenario.Host, budget time.Duration) error {
	if host.ID == "A" {
		return nil
	}
	var offset, rtt time.Duration
	for sample := 0; sample < 3; sample++ {
		o, r, err := t.Hub.clockSample(ctx, host.ID)
		if err != nil {
			return err
		}
		if sample == 0 || r < rtt {
			offset, rtt = o, r
		}
	}
	t.Hub.mu.Lock()
	if link := t.Hub.nodes[host.ID]; link != nil {
		now := time.Now().UTC()
		link.state.ClockOffsetMS = float64(offset) / float64(time.Millisecond)
		link.state.ClockRTTMS = float64(rtt) / float64(time.Millisecond)
		link.state.ClockCheckedAt = &now
	}
	t.Hub.mu.Unlock()
	if time.Duration(math.Abs(float64(offset)))+rtt/2 > budget {
		return fmt.Errorf("节点 %s：时钟偏差 %.1f ms，往返 %.1f ms，超出轮次同步预算 %d ms；请检查节点校时和网络延迟", host.ID, float64(offset)/float64(time.Millisecond), float64(rtt)/float64(time.Millisecond), budget.Milliseconds())
	}
	return nil
}
