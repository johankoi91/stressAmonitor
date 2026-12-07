package worker

import (
	"bytes"
	"container/list"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const maxPreview = 4096
const bodyBudget = 32 << 20
const masked = "[已脱敏]"

type bodyPreview struct {
	Text  string `json:"text,omitempty"`
	Bytes int    `json:"bytes"`
	Note  string `json:"note,omitempty"`
}
type exchangeDetail struct {
	Request  bodyPreview `json:"request"`
	Response bodyPreview `json:"response"`
	Error    string      `json:"error,omitempty"`
}
type previewCache struct {
	size  int
	order list.List
}

// Called with the service mutex held. Metadata remains available after eviction.
func (c *previewCache) keep(p *bodyPreview) {
	if len(p.Text) == 0 {
		return
	}
	c.order.PushBack(p)
	c.size += len(p.Text)
	for c.size > bodyBudget {
		oldest := c.order.Front()
		v := c.order.Remove(oldest).(*bodyPreview)
		c.size -= len(v.Text)
		v.Text = ""
		v.Note = "正文内存已回收"
	}
}

func sensitiveKey(k string) bool {
	k = strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(k))
	for _, term := range []string{"token", "authorization", "secret", "password", "passwd", "credential", "cookie", "apikey", "privatekey", "signature", "certificate", "accesskey"} {
		if strings.Contains(k, term) {
			return true
		}
	}
	return false
}

var inlineCredential = regexp.MustCompile(`(?i)(bearer\s+|basic\s+)[^\s,"';<>]+`)
var inlineField = regexp.MustCompile(`(?i)((?:[\w-]*(?:token|secret|password|credential|api[_-]?key|authorization|cookie)[\w-]*)["']?\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s,;&<>]+)`)

func scrubText(v string, secrets []string) string {
	for _, secret := range secrets {
		if secret != "" {
			v = strings.ReplaceAll(v, secret, masked)
		}
	}
	v = inlineCredential.ReplaceAllString(v, "${1}"+masked)
	return inlineField.ReplaceAllString(v, "${1}"+masked)
}
func clip(v string, max int) string {
	if len(v) <= max {
		return v
	}
	end := max
	for end > 0 && !utf8.RuneStart(v[end]) {
		end--
	}
	return strings.Clone(v[:end])
}
func knownSecrets(headers map[string]string) []string {
	var secrets []string
	for k, v := range headers {
		if sensitiveKey(k) && v != "" {
			secrets = append(secrets, v)
			if strings.EqualFold(k, "Authorization") {
				if _, tail, found := strings.Cut(v, "token="); found {
					if bare := strings.Trim(tail, "\"' "); bare != "" {
						secrets = append(secrets, bare)
					}
				}
			}
		}
	}
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	return secrets
}
func collect(v any, secrets *[]string) {
	switch n := v.(type) {
	case map[string]any:
		for k, x := range n {
			if s, ok := x.(string); ok && sensitiveKey(k) && s != "" {
				*secrets = append(*secrets, s)
			}
			collect(x, secrets)
		}
	case []any:
		for _, x := range n {
			collect(x, secrets)
		}
	}
}
func redact(v any, secrets []string) any {
	switch n := v.(type) {
	case map[string]any:
		for k, x := range n {
			if sensitiveKey(k) {
				n[k] = masked
			} else {
				n[k] = redact(x, secrets)
			}
		}
	case []any:
		for i, x := range n {
			n[i] = redact(x, secrets)
		}
	case string:
		return scrubText(n, secrets)
	}
	return v
}
func preview(raw []byte, secrets []string, credentialResponse bool) (bodyPreview, []string) {
	p := bodyPreview{Bytes: len(raw)}
	if len(raw) == 0 {
		return p, secrets
	}
	// Do not expand multi-megabyte upstream payloads into another object graph.
	if len(raw) > 512<<10 {
		p.Note = "正文超过 512 KiB，已省略"
		return p, secrets
	}
	var text string
	if json.Valid(raw) {
		var value any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			p.Note = "正文解析失败"
			return p, secrets
		}
		collect(value, &secrets)
		if _, object := value.(map[string]any); credentialResponse && !object {
			p.Note = "非预期的凭据响应，正文已隐藏"
			return p, secrets
		}
		clean, _ := json.MarshalIndent(redact(value, secrets), "", "  ")
		text = string(clean)
	} else {
		trimmed := bytes.TrimSpace(raw)
		if credentialResponse || bytes.HasPrefix(trimmed, []byte("{")) || bytes.HasPrefix(trimmed, []byte("[")) || !utf8.Valid(raw) {
			p.Note = "正文格式异常，原文已隐藏"
			return p, secrets
		}
		text = scrubText(string(raw), secrets)
	}
	p.Text = clip(text, maxPreview)
	if len(text) > len(p.Text) {
		p.Note = "仅显示前 4 KiB"
	}
	return p, secrets
}
