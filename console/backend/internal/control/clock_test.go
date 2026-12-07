package control

import (
	"context"
	"github.com/gorilla/websocket"
	"net/http/httptest"
	"rtcstress/internal/scenario"
	"rtcstress/internal/wire"
	"strings"
	"testing"
	"time"
)

func TestClockProbeAcceptsAlignedNodeAndRejectsClockSkew(t *testing.T) {
	for _, skew := range []time.Duration{0, time.Second} {
		t.Run(skew.String(), func(t *testing.T) {
			hub := NewHub([]string{"B"}, time.Second)
			defer hub.Close()
			server := httptest.NewServer(hub)
			defer server.Close()
			conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"?node=B", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.WriteJSON(wire.Frame{Type: "hello", Node: "B", BootID: "clock-test", Version: wire.Version}); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					var f wire.Frame
					if conn.ReadJSON(&f) != nil {
						return
					}
					if f.Type == "clock" {
						now := time.Now().UTC().Add(skew)
						_ = conn.WriteJSON(wire.Frame{Type: "result", RequestID: f.RequestID, ClockAt: &now})
					}
				}
			}()
			eventually(t, func() bool { return hub.Ready("B") })
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err = (&ClusterTransport{Hub: hub}).CheckClock(ctx, scenario.Host{ID: "B"}, 100*time.Millisecond)
			if (err != nil) != (skew != 0) {
				t.Fatal("clock admission incorrect", err)
			}
			_ = conn.Close()
			<-done
		})
	}
}
