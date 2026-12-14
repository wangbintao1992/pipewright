package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/huangchengsir/pipewright/internal/i18n"
)

// Telegram Bot API 投递。
//
// 配置 = Chat ID(非敏感)+ 可选 API 基址(默认 https://api.telegram.org,便于自建反代)
// + Bot Token(走 vault 加密,write-only,与 email SMTP 密码同一套密文模式)。
// 报文形状:
//
//	POST {base}/bot{token}/sendMessage
//	{"chat_id":"<id>","text":"<标题 + 正文 + 字段>"}
//
// 成功判定:HTTP 2xx 且返回 JSON ok=true。Telegram 通常用 4xx + description 表示错误,
// 但代理/网关也可能改写状态码,因此两者都解析。
func (s *service) sendTelegram(ctx context.Context, ch *Channel, sealed []byte, payload Payload) error {
	if len(sealed) == 0 {
		return fmt.Errorf("Telegram Bot Token 未配置")
	}
	token, err := s.openSecret(sealed)
	if err != nil {
		return fmt.Errorf("Telegram Bot Token 不可用:保险库未配置或密文损坏")
	}
	token = strings.TrimSpace(token)
	if !validTelegramToken(token) {
		return fmt.Errorf("Telegram Bot Token 格式非法")
	}

	base := strings.TrimRight(strings.TrimSpace(ch.Config.TelegramAPIBase), "/")
	if base == "" {
		base = defaultTelegramAPIBase
	}
	if !validWebhookURL(base) {
		return fmt.Errorf("Telegram API 地址不被允许:仅 http/https,且不可指向云元数据/链路本地地址")
	}
	target := base + "/bot" + token + "/sendMessage"

	body := telegramMessageBody{
		ChatID: strings.TrimSpace(ch.Config.TelegramChatID),
		Text:   renderTelegramText(payload),
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("Telegram 载荷序列化失败")
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("Telegram 请求构造失败:地址可能非法")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Pipewright-notify/1")

	resp, err := s.client.Do(req)
	if err != nil {
		return mapWebhookTransportError(err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxWebhookRespBytes))
	var result telegramResp
	parseErr := json.Unmarshal(respBody, &result)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if parseErr == nil && strings.TrimSpace(result.Description) != "" {
			return fmt.Errorf("Telegram 接收端返回 HTTP %d:%s", resp.StatusCode, strings.TrimSpace(result.Description))
		}
		return fmt.Errorf("Telegram 接收端返回非 2xx 状态:HTTP %d", resp.StatusCode)
	}
	if parseErr != nil {
		return fmt.Errorf("Telegram 返回体无法解析,投递结果未知")
	}
	if !result.OK {
		msg := strings.TrimSpace(result.Description)
		if msg == "" {
			return fmt.Errorf("Telegram 机器人拒收:ok=false")
		}
		return fmt.Errorf("Telegram 机器人拒收:%s", msg)
	}
	return nil
}

type telegramMessageBody struct {
	ChatID string `json:"chat_id"`
	Text   string `json:"text"`
}

type telegramResp struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
}

const defaultTelegramAPIBase = "https://api.telegram.org"

// validTelegramToken 做最小格式校验:Telegram token 形如 "<bot_id>:<secret>"。
// 拒绝路径分隔符/空白/query 字符,避免 Token 被拼进 URL 时改变请求目标。
func validTelegramToken(token string) bool {
	if len(token) < 20 || len(token) > 200 || !strings.Contains(token, ":") {
		return false
	}
	for _, r := range token {
		if r <= ' ' || r == '/' || r == '?' || r == '#' || r == '%' || r == '\\' {
			return false
		}
	}
	return true
}

// renderTelegramText 生成纯文本消息(不启用 parse_mode,避免 Markdown 转义问题)。
func renderTelegramText(p Payload) string {
	var b strings.Builder
	title := strings.TrimSpace(p.Title)
	if title == "" {
		title = i18n.T(p.Lang, "Pipewright 通知")
	}
	b.WriteString(title)
	if body := strings.TrimSpace(p.Body); body != "" {
		b.WriteString("\n\n")
		b.WriteString(body)
	}
	for _, key := range orderedFieldKeys(p.Fields) {
		b.WriteString("\n")
		b.WriteString(feishuFieldLabel(key, p.Lang))
		b.WriteString(": ")
		b.WriteString(p.Fields[key])
	}
	return b.String()
}
