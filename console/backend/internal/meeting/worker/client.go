// Package worker implements meeting membership and the in-memory operator queue.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const DefaultHost = ""
const DefaultApp = "50b7cb2ccd4f46f7936d0e2a52e56d1d"
const PrivateHost = "https://api-solutions-private.agoralab.co"
const TestHost = "https://api-solutions-test.shengwang.cn"
const TestApp = "f488493d1886435f963dfb3d95984fd4"

var roomPattern = regexp.MustCompile(`^[1-9][0-9]{8}$`)

type obj = map[string]any

type Client struct {
	Host, App string
	http      *http.Client
	interval  time.Duration
	mu        sync.Mutex
	next      time.Time
}

func NewClient(host, app string, interval time.Duration) (*Client, error) {
	if host != "" {
		if !strings.Contains(host, "://") {
			host = "https://" + host
		}
		u, err := url.Parse(host)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("会议服务地址无效")
		}
		host = u.Scheme + "://" + u.Host
	}
	if app == "" {
		if host == PrivateHost || host == DefaultHost {
			app = DefaultApp
		} else {
			app = TestApp
		}
	}
	return &Client{Host: host, App: app, interval: interval, http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type serviceError struct {
	step           string
	status, code   int
	message, trace string
}

func (e *serviceError) Error() string {
	return fmt.Sprintf("%s失败，HTTP %d，业务码 %d，%s %s", e.step, e.status, e.code, e.message, e.trace)
}
func isCode(err error, code, status int) bool {
	var e *serviceError
	return errors.As(err, &e) && e.code == code && (e.status == 200 || e.status == status)
}
func (c *Client) call(ctx context.Context, step, method, path string, headers map[string]string, payload any, out any, checks ...func() error) (callErr error) {
	if c.Host == "" {
		return errors.New("请先填写并保存目标会议服务地址")
	}
	var body io.Reader
	var requestBytes []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		requestBytes = b
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Host+path, body)
	if err != nil {
		return err
	}
	for key, v := range headers {
		req.Header.Set(key, v)
	}
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if rec, ok := ctx.Value(recorderKey{}).(recorder); ok {
		if err := rec.service.pacer.wait(ctx); err != nil {
			return err
		}
	} else {
		c.mu.Lock()
		when := time.Now()
		if c.next.After(when) {
			when = c.next
		}
		c.next = when.Add(c.interval)
		c.mu.Unlock()
		if delay := time.Until(when); delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	_, recording := ctx.Value(recorderKey{}).(recorder)
	secrets := knownSecrets(headers)
	var request, response bodyPreview
	if recording {
		request, _ = preview(requestBytes, secrets, false)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Once an entry is sent, collect its bounded response even if RTC stops.
	// Its userToken is needed to undo the entry. Later steps use the original context.
	if recording && step == "入会" {
		req = req.WithContext(context.WithoutCancel(ctx))
	}
	finish := beginRequest(ctx, step, method, path, request)
	var status int
	var code *int
	var trace string
	defer func() {
		failure := ""
		if callErr != nil && recording {
			failure = clip(scrubText(callErr.Error(), secrets), 2048)
		}
		finish(status, code, clip(scrubText(trace, secrets), 256), callErr, response, failure)
	}()
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s请求失败: %w", step, err)
	}
	defer resp.Body.Close()
	status = resp.StatusCode
	trace = resp.Header.Get("x-trace-id")
	var result struct {
		Code                  *int
		Msg, Message, TraceID string
		Data                  json.RawMessage
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if recording {
		response, secrets = preview(raw, secrets, strings.HasSuffix(req.URL.Path, "/token"))
	}
	if len(raw) > 8<<20 {
		return fmt.Errorf("%s响应超过读取上限 8 MiB", step)
	}
	if err != nil {
		return fmt.Errorf("%s响应读取失败: %w", step, err)
	}
	if json.Unmarshal(raw, &result) != nil || result.Code == nil {
		return fmt.Errorf("%s响应格式无效，HTTP %d", step, resp.StatusCode)
	}
	code = result.Code
	if result.TraceID != "" {
		trace = result.TraceID
	}
	if resp.StatusCode/100 != 2 || *result.Code != 0 {
		msg := result.Msg
		if msg == "" {
			msg = result.Message
		}
		trace := result.TraceID
		if trace == "" {
			trace = resp.Header.Get("x-trace-id")
		}
		return &serviceError{step, resp.StatusCode, *result.Code, clip(scrubText(msg, secrets), 1024), clip(scrubText(trace, secrets), 256)}
	}
	if out != nil {
		if err = json.Unmarshal(result.Data, out); err != nil {
			return fmt.Errorf("%s响应数据无效: %w", step, err)
		}
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) Create(ctx context.Context, room, name, user, creator string) (string, error) {
	if room != "" && !roomPattern.MatchString(room) || room == "" && name == "" {
		return "", errors.New("需要有效的会议号或会议名称")
	}
	if name == "" {
		name = room
	}
	now := time.Now()
	flags := obj{}
	for _, k := range []string{"live", "interpreter", "recording", "clientRecording", "room:detail", "caption", "transcribe", "setting:virtualBackground", "setting:beautyMode"} {
		flags[k] = 1
	}
	p := obj{"roomName": name, "startTime": now.UnixMilli(), "endTime": now.Add(24 * time.Hour).UnixMilli(), "sceneType": 11, "widgets": obj{}, "aimm": obj{"state": 0}, "version": "3.11.0", "security": obj{"waitingRoom": obj{"enable": 0}, "joinWithMuteAudio": obj{"enable": 0}, "joinWithCloseVideo": obj{"enable": 0}, "joinBeforeHost": obj{"enable": 1}}, "setting": obj{"ability": flags, "streamLimit": obj{}}}
	if room != "" {
		p["roomUuid"] = room
	}
	if user != "" {
		p["userName"] = user
	}
	if creator != "" {
		p["creatorUuid"] = creator
	}
	var res struct{ RoomID string }
	err := c.call(ctx, "建房", "POST", "/conference/companys/v1/rooms", map[string]string{"Referer": "https://solutions-apaas.agora.io/"}, p, &res, func() error {
		if !roomPattern.MatchString(res.RoomID) || room != "" && room != res.RoomID {
			return errors.New("建房返回会议号与请求不符")
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return res.RoomID, nil
}

type Member struct {
	NodeID                string
	ChannelIndex          int
	Room, UID, User, Name string
	Audio, Video          int
}
type joinResponse struct {
	LocalUser struct {
		UserUUID, UserToken, UserName string
		StreamUUID                    json.RawMessage
		Streams                       []map[string]json.RawMessage
	}
	Room struct{ RoomInfo struct{ RoomUUID string } }
}

func streamID(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func (c *Client) Join(ctx context.Context, m Member) (obj, error) {
	return c.join(ctx, m, nil)
}
func (c *Client) join(ctx context.Context, m Member, onEntry func(exitSession)) (obj, error) {
	uid, err := strconv.ParseUint(m.UID, 10, 32)
	if err != nil || uid < 1000 || strconv.FormatUint(uid, 10) != m.UID || !roomPattern.MatchString(m.Room) || m.Audio < 0 || m.Audio > 1 || m.Video < 0 || m.Video > 1 {
		return nil, errors.New("房间、主流 ID 或音视频状态无效")
	}
	if m.User == "" {
		m.User = m.UID
	}
	if m.Name == "" {
		m.Name = "用户-" + m.UID
	}
	user := url.PathEscape(m.User)
	app := url.PathEscape(c.App)
	var ticket struct{ Token string }
	err = c.call(ctx, "获取参会者 token", "GET", "/conference/companys/v1/apaas/room/"+m.Room+"/user/"+user+"/role/2/token?expire=86400", nil, nil, &ticket, func() error {
		if ticket.Token == "" {
			return errors.New("签发响应缺少参会者 token")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Authorization": `agora token="` + ticket.Token + `"`, "X-Agora_token": ticket.Token, "X-Agora-Uid": m.User}
	stream := obj{"streamName": "default", "audioSourceType": 1, "videoSourceType": 1, "audioSourceState": m.Audio, "audioState": m.Audio, "videoSourceState": m.Video, "videoState": m.Video}
	p := obj{"role": "participant", "userName": m.Name, "streamUuid": m.UID, "streams": []obj{stream}, "platform": 1, "version": "3.11.0"}
	var r joinResponse
	entry := func() error {
		return c.call(ctx, "入会", "PUT", "/cn/conference/apps/"+app+"/v1/rooms/"+m.Room+"/users/"+user+"/entry", headers, p, &r, func() error {
			if r.LocalUser.UserUUID != m.User || streamID(r.LocalUser.StreamUUID) != m.UID || r.Room.RoomInfo.RoomUUID == "" {
				return errors.New("入会返回的用户、主流或内部房间号无效")
			}
			return nil
		})
	}
	err = entry()
	if isCode(err, 20404100, 404) {
		_, err = c.Create(ctx, m.Room, "", "", "")
		if err == nil || isCode(err, 20409100, 409) {
			err = entry()
		}
	}
	if err != nil {
		return nil, err
	}
	local := r.LocalUser
	room := r.Room.RoomInfo.RoomUUID
	if onEntry != nil {
		onEntry(exitSession{room, local.UserUUID, ticket.Token, local.UserToken})
	}
	if local.UserToken != "" {
		headers["token"] = local.UserToken
	}
	if err = c.call(ctx, "上报在线", "PUT", "/cn/scene/apps/"+app+"/v1/rooms/"+url.PathEscape(room)+"/users/"+user+"/states/1", headers, nil, nil); err != nil {
		return nil, err
	}
	result := obj{"roomUuid": room, "userUuid": m.User, "userName": local.UserName, "streamUuid": m.UID, "online": true}
	for _, k := range []string{"audioState", "videoState", "audioSourceState", "videoSourceState"} {
		result[k] = nil
	}
	for _, s := range local.Streams {
		if streamID(s["streamUuid"]) == m.UID {
			for _, k := range []string{"audioState", "videoState", "audioSourceState", "videoSourceState"} {
				result[k] = s[k]
			}
			break
		}
	}
	return result, nil
}
