package scenario

import (
	"strings"
	"testing"
)

func TestSDKLogUploadServer(t *testing.T) {
	for _, tc := range []struct {
		name string
		info *SDKLogUploadServerInfo
		want *SDKLogUploadServerInfo
	}{
		{"old config", nil, nil},
		{"blank domain", &SDKLogUploadServerInfo{ServerPath: "/log", ServerPort: 8443, ServerHTTPS: true}, nil},
		{"https", &SDKLogUploadServerInfo{"logs.example.test", "/rtc/upload", 8443, true}, &SDKLogUploadServerInfo{"logs.example.test", "/rtc/upload", 8443, true}},
		{"http", &SDKLogUploadServerInfo{"127.0.0.1", "/upload", 8080, false}, &SDKLogUploadServerInfo{"127.0.0.1", "/upload", 8080, false}},
		{"trim and default path", &SDKLogUploadServerInfo{" logs.example.test ", "", 443, true}, &SDKLogUploadServerInfo{"logs.example.test", "/", 443, true}},
		{"ipv6", &SDKLogUploadServerInfo{"2001:db8::1", "/upload", 8443, true}, &SDKLogUploadServerInfo{"2001:db8::1", "/upload", 8443, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Config{SDKLogUploadServer: tc.info}
			got, err := c.LogUploadServer()
			if err != nil || (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Fatalf("got=%+v want=%+v err=%v", got, tc.want, err)
			}
		})
	}
	for _, domain := range []string{"https://logs.example.test", "logs.example.test:8443", "logs.example.test/upload", "a..test", "-a.test", "a-.test", "a test", "a@host", "a?query", "a#frag", strings.Repeat("a", 254)} {
		c := Config{SDKLogUploadServer: &SDKLogUploadServerInfo{domain, "/upload", 443, true}}
		if _, err := c.LogUploadServer(); err == nil {
			t.Fatal("Invalid domain accepted:", domain)
		}
	}
	for _, path := range []string{"upload", "/log?q=1", "/log#fragment", "/a b", "/a\nfile", "/a\x00file", "/" + strings.Repeat("a", 2048)} {
		c := Config{SDKLogUploadServer: &SDKLogUploadServerInfo{"logs.example.test", path, 443, true}}
		if _, err := c.LogUploadServer(); err == nil {
			t.Fatal("Invalid path accepted:", path)
		}
	}
	for _, port := range []int{-1, 0, 65536} {
		c := Config{SDKLogUploadServer: &SDKLogUploadServerInfo{"logs.example.test", "/upload", port, true}}
		if _, err := c.LogUploadServer(); err == nil {
			t.Fatal("Invalid port accepted:", port)
		}
	}
}

func TestSDKLogUploadNormalizationDoesNotMutateSnapshots(t *testing.T) {
	original := &SDKLogUploadServerInfo{" logs.example.test ", "", 443, true}
	c := Defaults()
	c.SDKLogUploadServer = original
	normalized := c.Normalized()
	if normalized.SDKLogUploadServer == original || normalized.SDKLogUploadServer.ServerPath != "/" || original.ServerPath != "" || original.ServerDomain != " logs.example.test " {
		t.Fatal("Normalization mutated a saved snapshot")
	}
	if err := c.Validate(false); err != nil {
		t.Fatal(err)
	}
	c.Engine = "native"
	if err := c.Validate(false); err == nil {
		t.Fatal("Legacy worker silently ignored SDK log upload config")
	}
	c.SDKLogUploadServer = nil
	if err := c.Validate(false); err != nil {
		t.Fatal("Old config rejected", err)
	}
}
