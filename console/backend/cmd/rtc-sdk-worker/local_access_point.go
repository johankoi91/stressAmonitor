//go:build linux && cgo && agora_sdk

package main

import (
	"fmt"
	"net"

	sdk "github.com/AgoraIO-Extensions/Agora-Golang-Server-SDK/v2/go_sdk/rtc"
	"rtcstress/internal/scenario"
)

type localAccessPointConfigurer interface {
	SetLocalAccessPoint(*sdk.LocalAccessPointConfiguration) int
}

func configureLocalAccessPoint(service localAccessPointConfigurer, config scenario.Config, server *scenario.SDKLogUploadServerInfo) error {
	if config.AP == "" {
		return fmt.Errorf("请填写私有 AP 地址")
	}
	local := &sdk.LocalAccessPointConfiguration{
		VerifyDomainName: config.APCert,
		Mode:             sdk.LocalProxyModeLocalOnly,
		DisableAut:       !config.UseAUT,
	}
	if server != nil {
		local.AdvancedConfig.LogUploadServerInfo = sdk.LogUploadServerInfo{
			ServerDomain: server.ServerDomain,
			ServerPath:   server.ServerPath,
			ServerPort:   server.ServerPort,
			ServerHTTPS:  server.ServerHTTPS,
		}
	}
	if net.ParseIP(config.AP) != nil {
		local.IPList = []string{config.AP}
	} else {
		local.DomainList = []string{config.AP}
	}
	if status := service.SetLocalAccessPoint(local); status != 0 {
		return fmt.Errorf("SDK 私有 AP 配置失败: %d", status)
	}
	return nil
}
