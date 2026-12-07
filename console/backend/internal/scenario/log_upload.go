package scenario

import (
	"errors"
	"net"
	"strings"
	"unicode"
)

// SDKLogUploadServerInfo maps directly to the native SDK's LogUploadServerInfo.
// Centers and agents can handle these values without importing CGO bindings.
type SDKLogUploadServerInfo struct {
	ServerDomain string `json:"serverDomain"`
	ServerPath   string `json:"serverPath"`
	ServerPort   int    `json:"serverPort"`
	ServerHTTPS  bool   `json:"serverHttps"`
}

// A blank domain leaves the SDK's default upload target unchanged for new tasks.
func (c Config) LogUploadServer() (*SDKLogUploadServerInfo, error) {
	info := c.Normalized().SDKLogUploadServer
	if info == nil || info.ServerDomain == "" {
		return nil, nil
	}
	if !validLogUploadHost(info.ServerDomain) {
		return nil, errors.New("SDK 日志上传域名须为域名或 IP，不要填写协议、端口或路径")
	}
	if len(info.ServerPath) > 2048 || !strings.HasPrefix(info.ServerPath, "/") || strings.ContainsAny(info.ServerPath, "?#\\") || strings.IndexFunc(info.ServerPath, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return nil, errors.New("SDK 日志上传路径须以 / 开头，且不能包含空白、查询参数或片段")
	}
	if info.ServerPort < 1 || info.ServerPort > 65535 {
		return nil, errors.New("SDK 日志上传端口须为 1～65535")
	}
	return info, nil
}

func validLogUploadHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) < 1 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}
