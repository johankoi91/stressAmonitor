package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Settings are operator preferences. Job progress and request history stay in memory.
type Settings struct {
	Host        string `json:"host"`
	AppID       string `json:"appId"`
	MaxJobs     int    `json:"maxJobs"`
	MaxMembers  int    `json:"maxMembers"`
	MemberRate  int    `json:"memberRate"`
	RequestRate int    `json:"requestRate"`
	TimeoutSec  int    `json:"timeoutSec"`
}

var appPattern = regexp.MustCompile(`^[[:xdigit:]]{32}$`)

func origin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", errors.New("地址须为 HTTP(S) 服务根地址")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}
func (s Settings) validate(allowUnconfigured bool) (Settings, error) {
	if !allowUnconfigured || s.Host != "" {
		h, err := origin(s.Host)
		if err != nil {
			return s, err
		}
		s.Host = h
	}
	s.AppID = strings.TrimSpace(s.AppID)
	if !appPattern.MatchString(s.AppID) {
		return s, errors.New("App ID 应为 32 位十六进制字符")
	}
	if s.MaxJobs < 1 || s.MaxJobs > 8 || s.MaxMembers < 1 || s.MaxMembers > 32 || s.MemberRate < 1 || s.MemberRate > 30 || s.RequestRate < 1 || s.RequestRate > 100 || s.TimeoutSec < 1 || s.TimeoutSec > 120 {
		return s, errors.New("任务并发须为 1–8，成员并发 1–32，入会速率 1–30，请求速率 1–100，超时 1–120 秒")
	}
	return s, nil
}
func (s *Service) Configure(file, _ string) error {
	return s.ConfigureDefaults(file, "")
}

func (s *Service) ConfigureDefaults(file, defaultsFile string) error {
	s.settingsFile = file
	source := file
	if file != "" {
		if _, err := os.Stat(file); err != nil && !os.IsNotExist(err) {
			return err
		} else if os.IsNotExist(err) {
			source = ""
		}
	}
	if source == "" {
		source = defaultsFile
	}
	if source == "" {
		return nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	var cfg Settings
	if err = json.Unmarshal(data, &cfg); err != nil {
		return err
	}
	return s.applySettings(cfg, source == defaultsFile && file != "", true)
}

func (s *Service) apply(cfg Settings, persist bool) error {
	return s.applySettings(cfg, persist, false)
}
func (s *Service) applySettings(cfg Settings, persist, allowUnconfigured bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := cfg.validate(allowUnconfigured)
	if err != nil {
		return err
	}
	c, err := NewClient(cfg.Host, cfg.AppID, 0)
	if err != nil {
		return err
	}
	c.http.Timeout = time.Duration(cfg.TimeoutSec) * time.Second
	if persist && s.settingsFile != "" {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		dir := filepath.Dir(s.settingsFile)
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, "settings-*.tmp")
		if err != nil {
			return fmt.Errorf("写入会议配置失败: %w", err)
		}
		defer os.Remove(f.Name())
		_, writeErr := f.Write(data)
		closeErr := f.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
		if err = os.Rename(f.Name(), s.settingsFile); err != nil {
			return err
		}
	}
	s.settings = cfg
	s.client = c
	s.pacer.update(cfg.RequestRate)
	select {
	case s.reschedule <- struct{}{}:
	default:
	}
	return nil
}

func (s *Service) configHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var cfg Settings
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		if err := d.Decode(&cfg); err != nil {
			send(w, 400, obj{"error": "会议设置格式无效"})
			return
		}
		if err := s.apply(cfg, true); err != nil {
			send(w, 400, obj{"error": err.Error()})
			return
		}
	}
	s.mu.Lock()
	out := obj{"settings": s.settings, "rtcUrl": s.rtcOrigin, "publicUrl": s.publicURL, "listenAddress": s.receivingAddr}
	s.mu.Unlock()
	send(w, 200, out)
}

type requestPacer struct {
	mu       sync.Mutex
	interval time.Duration
	last     time.Time
	changed  chan struct{}
}

func (p *requestPacer) update(rate int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.interval = time.Second / time.Duration(rate)
	if p.changed != nil {
		close(p.changed)
	}
	p.changed = make(chan struct{})
}
func (p *requestPacer) wait(ctx context.Context) error {
	for {
		p.mu.Lock()
		now := time.Now()
		delay := p.last.Add(p.interval).Sub(now)
		if delay <= 0 {
			p.last = now
			p.mu.Unlock()
			return nil
		}
		changed := p.changed
		p.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}
