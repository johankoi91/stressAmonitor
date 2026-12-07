//go:build linux && cgo && agora_sdk

package main

import (
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/AgoraIO-Extensions/Agora-Golang-Server-SDK/v2/go_sdk/rtc"
	"rtcstress/internal/scenario"
)

type localAccessPointRecorder struct {
	config *sdk.LocalAccessPointConfiguration
	status int
	calls  int
}

func (r *localAccessPointRecorder) SetLocalAccessPoint(config *sdk.LocalAccessPointConfiguration) int {
	r.config = config
	r.calls++
	return r.status
}

func TestLogUploadMapsFieldsAndPreservesAPSettings(t *testing.T) {
	for _, ap := range []string{"127.0.0.1", "ap.example.test"} {
		for _, aut := range []bool{false, true} {
			r := &localAccessPointRecorder{}
			c := scenario.Config{AP: ap, APCert: "cert.example.test", UseAUT: aut, SDKLogUploadServer: &scenario.SDKLogUploadServerInfo{ServerDomain: "logs.example.test", ServerPath: "/rtc/upload", ServerPort: 8443, ServerHTTPS: true}}
			if err := configureLocalAccessPoint(r, c, c.SDKLogUploadServer); err != nil {
				t.Fatal(err)
			}
			got := r.config
			if r.calls != 1 || got == nil || got.VerifyDomainName != c.APCert || got.DisableAut != !aut || got.Mode != sdk.LocalProxyModeLocalOnly {
				t.Fatal("AP configuration changed", got)
			}
			if ap == "127.0.0.1" && (len(got.IPList) != 1 || got.IPList[0] != ap || len(got.DomainList) != 0) {
				t.Fatal("IP access point lost")
			}
			if ap == "ap.example.test" && (len(got.DomainList) != 1 || got.DomainList[0] != ap || len(got.IPList) != 0) {
				t.Fatal("domain access point lost")
			}
			want := sdk.LogUploadServerInfo{ServerDomain: "logs.example.test", ServerPath: "/rtc/upload", ServerPort: 8443, ServerHTTPS: true}
			if got.AdvancedConfig.LogUploadServerInfo != want {
				t.Fatal("SDK log upload fields differ", got.AdvancedConfig.LogUploadServerInfo)
			}
		}
	}
	r := &localAccessPointRecorder{}
	if err := configureLocalAccessPoint(r, scenario.Config{}, nil); err == nil || r.calls != 0 {
		t.Fatal("missing AP should fail before calling the SDK")
	}
	c := scenario.Config{AP: "ap.example.test", APCert: "cert.example.test"}
	if err := configureLocalAccessPoint(r, c, nil); err != nil {
		t.Fatal(err)
	}
	if r.calls != 1 || len(r.config.DomainList) != 1 || r.config.DomainList[0] != c.AP || r.config.AdvancedConfig.LogUploadServerInfo != (sdk.LogUploadServerInfo{}) {
		t.Fatal("AP must be configured even without a log upload server", r.config)
	}
	r.status = -7
	err := configureLocalAccessPoint(r, c, nil)
	if err == nil || !strings.Contains(err.Error(), "-7") {
		t.Fatal("SDK rejected settings without surfacing the error", err)
	}
}

func TestNativeSDKAcceptsPreConnectConfiguration(t *testing.T) {
	config := sdk.NewAgoraServiceConfig()
	config.AppId = strings.Repeat("1", 32)
	config.EnableAudioDevice, config.EnableVideo, config.EnableAudioProcessor = false, true, true
	config.IdleMode, config.APMModel = false, 0
	config.AudioScenario = sdk.AudioScenarioDefault
	config.ConfigDir, config.DataDir = t.TempDir(), t.TempDir()
	config.LogPath, config.LogLevel = filepath.Join(t.TempDir(), "sdk.log"), 0
	service, err := sdk.NewService(config)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Release()
	publish := sdk.NewRtcConPublishConfig()
	publish.IsPublishAudio, publish.IsPublishVideo = false, false
	publish.AudioPublishType = sdk.AudioPublishTypeNoPublish
	connection := service.NewRtcConnection(&sdk.RtcConnectionConfig{ClientRole: sdk.ClientRoleAudience, AutoSubscribeVideo: true}, publish)
	if connection == nil {
		t.Fatal("native Connection creation failed")
	}
	defer connection.Release()
	// No Connect call: this verifies the native API without joining any channel.
	if ret := subscribeEncodedVideo(connection); ret != 0 {
		t.Fatalf("SubscribeAllVideo returned %d before Connect", ret)
	}
	c := scenario.Config{AP: "127.0.0.1", APCert: "ap.example.test", UseAUT: true, SDKLogUploadServer: &scenario.SDKLogUploadServerInfo{ServerDomain: "logs.example.test", ServerPath: "/rtc/upload", ServerPort: 8443, ServerHTTPS: true}}
	if err := configureLocalAccessPoint(service, c, c.SDKLogUploadServer); err != nil {
		t.Fatal(err)
	}
}
