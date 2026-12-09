package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rtcstress/internal/scenario"
)

func TestSDKLogsCleanedAfterChildExit(t *testing.T) {
	for _, mode := range []string{"stop", "crash"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			node := filepath.Join(dir, "console-runs/current/A")
			service := filepath.Join(node, "A-001/service-001")
			history := filepath.Join(dir, "console-runs/previous/A/A-001/service-001")
			if err := os.MkdirAll(history, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(history, "sdk.log"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TEST_SDK_SERVICE", service)
			t.Setenv("TEST_SDK_MODE", mode)
			script := `#!/bin/sh
set -eu
read -r request
mkdir -p "$TEST_SDK_SERVICE/compressed"
cd "$TEST_SDK_SERVICE"
touch sdk.log agorareport.dat compressed/1_2.zip
if [ "$TEST_SDK_MODE" = stop ]; then
  read -r command
fi
# Simulate logs flushed by the SDK during shutdown.
touch sdk.1.log agoraapi.log agoraapi.2.log
if [ "$TEST_SDK_MODE" = crash ]; then exit 7; fi
`
			binary := filepath.Join(dir, "fake-sdk")
			if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			// The child can receive stop while it is still initializing.
			control := make(chan Command, 1)
			if mode == "stop" {
				control <- Command{Type: "stop"}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			req := Request{TaskID: "current", WorkDir: dir, Binary: binary,
				Config: scenario.Config{ReadyTimeoutSec: 3},
				Plan:   scenario.HostPlan{Host: "A", Processes: []scenario.Process{{ID: "A-001"}}}}
			err := runSDKProcesses(ctx, cancel, req, &emitter{encoder: json.NewEncoder(io.Discard)}, control)
			if (err != nil) != (mode == "crash") {
				t.Fatalf("unexpected worker result: %v", err)
			}
			for _, name := range []string{"sdk.log", "sdk.1.log", "agoraapi.log", "agoraapi.2.log", "compressed/1_2.zip"} {
				if _, err := os.Stat(filepath.Join(service, name)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("%s was not cleaned: %v", name, err)
				}
			}
			for _, path := range []string{filepath.Join(service, "agorareport.dat"), filepath.Join(history, "sdk.log")} {
				if _, err := os.Stat(path); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
