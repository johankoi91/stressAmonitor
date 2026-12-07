package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"rtcstress/internal/scenario"
)

type completionSender struct {
	ctx           context.Context
	defaultOrigin string
	allowed       map[string]bool
	secret        string
	client        *http.Client
}

func notificationOrigin(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("通知地址请填写主机和端口，例如 127.0.0.1:8812")
	}
	host, port, err := net.SplitHostPort(u.Host)
	n, e := strconv.Atoi(port)
	if err != nil || e != nil || n < 1 || n > 65535 {
		return "", errors.New("通知地址必须含有效端口")
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(host), strconv.Itoa(n)), nil
}

// ConfigureNotifications runs before HTTP starts accepting scene changes.
func (m *Manager) ConfigureNotifications(ctx context.Context, base, extra, secret string) error {
	if base == "" {
		base = "127.0.0.1:8812"
	}
	origin, err := notificationOrigin(base)
	if err != nil {
		return err
	}
	s := &completionSender{ctx: ctx, defaultOrigin: origin, allowed: map[string]bool{origin: true}, secret: secret, client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	for _, raw := range strings.Split(extra, ",") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		a, err := notificationOrigin(raw)
		if err != nil {
			return err
		}
		s.allowed[a] = true
	}
	m.sender = s
	return nil
}
func (m *Manager) notificationConfig(c *scenario.Config) error {
	if m.sender == nil {
		return nil
	}
	origin := m.sender.defaultOrigin
	if c.NotifyAddress != nil {
		value := strings.TrimSpace(*c.NotifyAddress)
		if value == "" {
			origin = ""
		} else {
			var err error
			origin, err = notificationOrigin(value)
			if err != nil {
				return err
			}
			if !m.sender.allowed[origin] {
				return errors.New("通知地址尚未配置为此部署的接收端")
			}
		}
	}
	c.NotifyAddress = &origin
	return nil
}

func (s *completionSender) deliver(t Task, hosts []scenario.Host, kind string, end time.Time) error {
	endpoint := *t.Config.NotifyAddress + "/api/events"
	data, err := json.Marshal(map[string]any{"type": kind, "startedAt": t.StartedAt, "expectedEndAt": end, "taskId": t.ID, "name": t.Name, "finishedAt": t.FinishedAt, "manifest": memberManifest(t.Config, t.Plan, hosts)})
	if err != nil {
		return err
	}
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Second * time.Duration(1<<(attempt-1)))
			select {
			case <-s.ctx.Done():
				timer.Stop()
				return s.ctx.Err()
			case <-timer.C:
			}
		}
		req, errBuild := http.NewRequestWithContext(s.ctx, http.MethodPost, endpoint, bytes.NewReader(data))
		if errBuild != nil {
			return errBuild
		}
		req.Header.Set("Content-Type", "application/json")
		if s.secret != "" {
			req.Header.Set("Authorization", "Bearer "+s.secret)
		}
		resp, errSend := s.client.Do(req)
		if errSend != nil {
			err = errSend
			continue
		}
		var ack struct {
			Received bool
			TaskID   string
		}
		errDecode := json.NewDecoder(resp.Body).Decode(&ack)
		resp.Body.Close()
		if resp.StatusCode/100 == 2 && errDecode == nil && ack.Received && ack.TaskID == t.ID {
			return nil
		}
		err = fmt.Errorf("会议接收端返回 HTTP %d，未确认接收", resp.StatusCode)
		if resp.StatusCode/100 == 4 && resp.StatusCode != 429 {
			return err
		}
	}
	return err
}
