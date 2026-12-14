package notify

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testTelegramToken = "123456789:AAHfakefakefakefakefakefakefakefakefake"

func TestTelegramSendSuccess(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotPath, gotBody = r.URL.Path, string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()

	s, _, _ := newSvc(t, srv.Client())
	ch, err := s.Create(ctx(), CreateInput{
		Name: "ops-tg", Type: TypeTelegram, Enabled: true,
		Config: Config{TelegramChatID: "-5307735801", TelegramAPIBase: srv.URL},
		Secret: testTelegramToken,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	res, err := s.Test(ctx(), ch.ID)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	if !res.OK {
		t.Fatalf("Telegram test 应成功: %+v", res)
	}
	if gotPath != "/bot"+testTelegramToken+"/sendMessage" {
		t.Fatalf("请求路径错: %q", gotPath)
	}
	var sent telegramMessageBody
	if err := json.Unmarshal([]byte(gotBody), &sent); err != nil {
		t.Fatalf("POST 体应为合法 JSON: %s", gotBody)
	}
	if sent.ChatID != "-5307735801" {
		t.Fatalf("chat_id 错: %q", sent.ChatID)
	}
	if !strings.Contains(sent.Text, "Pipewright 测试通知") || !strings.Contains(sent.Text, "测试通知") {
		t.Fatalf("text 应含标题与正文: %q", sent.Text)
	}
	if strings.Contains(sent.Text, "<b>") {
		t.Fatalf("纯文本模式不应含 HTML: %q", sent.Text)
	}
}

func TestTelegramRejectedDescription(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
	}))
	defer srv.Close()

	s, _, _ := newSvc(t, srv.Client())
	ch, err := s.Create(ctx(), CreateInput{
		Name: "tg", Type: TypeTelegram, Enabled: true,
		Config: Config{TelegramChatID: "-1", TelegramAPIBase: srv.URL}, Secret: testTelegramToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Test(ctx(), ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Error, "chat not found") {
		t.Fatalf("ok=false 应判失败并带 description: %+v", res)
	}
}

func TestTelegramRequiresChatIDTokenAndValidBase(t *testing.T) {
	s, _, _ := newSvc(t, http.DefaultClient)
	if _, err := s.Create(ctx(), CreateInput{Name: "x", Type: TypeTelegram, Enabled: true, Config: Config{TelegramChatID: "-1"}}); err != ErrInvalidConfig {
		t.Fatalf("缺 Token 应 ErrInvalidConfig,得 %v", err)
	}
	if _, err := s.Create(ctx(), CreateInput{Name: "x", Type: TypeTelegram, Enabled: true, Secret: testTelegramToken}); err != ErrInvalidConfig {
		t.Fatalf("缺 Chat ID 应 ErrInvalidConfig,得 %v", err)
	}
	if _, err := s.Create(ctx(), CreateInput{Name: "x", Type: TypeTelegram, Enabled: true, Config: Config{TelegramChatID: "-1"}, Secret: "bad token"}); err != ErrInvalidConfig {
		t.Fatalf("非法 Token 应 ErrInvalidConfig,得 %v", err)
	}
	if _, err := s.Create(ctx(), CreateInput{
		Name: "x", Type: TypeTelegram, Enabled: true,
		Config: Config{TelegramChatID: "-1", TelegramAPIBase: "http://169.254.169.254"},
		Secret: testTelegramToken,
	}); err != ErrSSRFBlocked {
		t.Fatalf("元数据地址应被 SSRF 拒绝,得 %v", err)
	}
}

func TestTelegramTokenIsWriteOnly(t *testing.T) {
	s, _, _ := newSvc(t, http.DefaultClient)
	ch, err := s.Create(ctx(), CreateInput{
		Name: "tg", Type: TypeTelegram, Enabled: true,
		Config: Config{TelegramChatID: "-1"}, Secret: testTelegramToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ch.HasSecret {
		t.Fatal("HasSecret 应为 true")
	}
	if rendered := fmt.Sprintf("%+v", ch); strings.Contains(rendered, testTelegramToken) {
		t.Fatalf("渠道视图泄漏 Token: %s", rendered)
	}
	// 空串不能清除 Telegram Token。
	empty := ""
	if _, err := s.Update(ctx(), ch.ID, UpdateInput{Secret: &empty}); err != ErrInvalidConfig {
		t.Fatalf("清空 Token 应被拒,得 %v", err)
	}
	// nil 保留既有 Token。
	if _, err := s.Update(ctx(), ch.ID, UpdateInput{}); err != nil {
		t.Fatalf("省略 Token 应保留: %v", err)
	}
}
