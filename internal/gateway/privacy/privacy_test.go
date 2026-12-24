package privacy

import (
	"strings"
	"testing"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
)

func redactAll(t *testing.T, text string) (string, *Session) {
	t.Helper()
	policy := DefaultPolicy()
	policy.Enabled = true
	s, err := NewSession(policy)
	if err != nil {
		t.Fatal(err)
	}
	return s.RedactText(text), s
}

func TestDetectKinds(t *testing.T) {
	cases := []struct {
		name string
		text string
		kind Kind
		gone string // substring that must not survive redaction
	}{
		{"email", "联系 alice.zhang@corp-internal.com 谢谢", KindEmail, "alice.zhang@corp-internal.com"},
		{"cn phone", "电话 13912345678", KindPhone, "13912345678"},
		{"cn phone +86", "电话 +86 13912345678", KindPhone, "13912345678"},
		{"intl phone", "call +44 20 7946 0958 now", KindPhone, "+44 20 7946 0958"},
		{"card", "卡号 6222021234567890128", KindPaymentCard, "6222021234567890128"},
		{"card grouped", "card 4111 1111 1111 1111 ok", KindPaymentCard, "4111 1111"},
		{"sk", "key sk-abcdefghijklmnopqrstuvwxyz0123456789", KindCommonSec, "sk-abcdefghij"},
		{"sk-ant", "key sk-ant-api03-abcdefghijklmnopqrstuvwxyz", KindCommonSec, "sk-ant-api03"},
		{"akia", "aws AKIAZZZZZZZZZZZZZZZZ end", KindCommonSec, "AKIAZZZZ"},
		{"ghp", "token ghp_abcdefghijklmnopqrstuvwxyz0123456789", KindCommonSec, "ghp_abcdefghij"},
		{"slack", "hook xoxb-1234567890-abcdefghijkl", KindCommonSec, "xoxb-1234567890"},
		{"bearer", "Authorization: Bearer abcdefghijklmnopqrstuvwxyz012345", KindCommonSec, "abcdefghijklmnopqrstuvwxyz012345"},
		{"assignment", `api_key = "supersecretvalue123"`, KindCommonSec, "supersecretvalue123"},
		{"password assignment", "password: hunter2hunter2", KindCommonSec, "hunter2hunter2"},
		{"private key", "-----BEGIN RSA PRIVATE KEY-----\nMIIBOgIBAAJBAK\n-----END RSA PRIVATE KEY-----", KindCommonSec, "MIIBOgIBAAJBAK"},
		{"ipv4 public", "server 203.0.114.9 down", KindIPAddress, "203.0.114.9"},
		{"ipv4 private", "内网 192.168.1.20", KindIPAddress, "192.168.1.20"},
		{"ipv6", "addr 2408:8207:1234::1 end", KindIPAddress, "2408:8207"},
		{"win user path", `打开 C:\Users\zhangsan\Documents\a.txt`, KindLocalPath, "zhangsan"},
		{"win generic path", `在 D:\projects\secret-app\main.go`, KindLocalPath, "secret-app"},
		{"unix home", "cat /home/zhangsan/.ssh/config", KindLocalPath, "zhangsan"},
		{"mac home", "cat /Users/zhangsan/Library/x", KindLocalPath, "zhangsan"},
		{"cn id", "身份证 11010519491231002X", KindCNIDCard, "11010519491231002X"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, s := redactAll(t, tc.text)
			if strings.Contains(out, tc.gone) {
				t.Errorf("original survived: %q -> %q", tc.text, out)
			}
			if s.Summary().Hits[tc.kind] == 0 {
				t.Errorf("kind %s not counted: %q -> %q hits=%v", tc.kind, tc.text, out, s.Summary().Hits)
			}
			// Restore must round-trip exactly.
			if back := s.RestoreText(out); back != tc.text {
				t.Errorf("restore mismatch: %q -> %q -> %q", tc.text, out, back)
			}
			// The redacted form must not re-trigger detection.
			again, s2 := redactAll(t, out)
			if again != out || s2.Summary().Total() != 0 {
				t.Errorf("placeholder re-detected: %q -> %q hits=%v", out, again, s2.Summary().Hits)
			}
		})
	}
}

func TestWhitelistAndFalsePositives(t *testing.T) {
	clean := []string{
		"示例邮箱 user@example.com 和 admin@example.org",
		"测试卡 4242 4242 4242 4242 不要用真卡",
		"客服电话 13800138000",
		"本地服务 http://127.0.0.1:3050/v1 和 0.0.0.0",
		"文档网段 192.0.2.10 与 2001:db8::1",
		"订单号 1234567890123456789 已发货",          // 19 digits, not Luhn
		"随机数字 6222021234567890124",             // card-shaped, bad Luhn
		"身份证示例 110105194912310021",             // bad check digit
		"api_key = process.env.OPENAI_API_KEY", // env reference, not a secret
		"password = \"your-password-here\"",
		"secret: ${MY_SECRET}",
		"版本 v1.2.3.4.5 已发布",
		"时间 12:30:45 开始",
		"MAC 地址 aa:bb:cc:dd:ee:ff",
		"普通代码 func main() { x := 139123456789 }", // 12-digit number, not a phone
		"路径 /home/redacted-abc123/file 和 C:\\Users\\Public\\x",
		"AWS 文档示例 AKIAIOSFODNN7EXAMPLE",
	}
	for _, text := range clean {
		out, s := redactAll(t, text)
		if out != text || s.Summary().Total() != 0 {
			t.Errorf("false positive: %q -> %q hits=%v", text, out, s.Summary().Hits)
		}
	}
}

func TestSameValueSamePlaceholder(t *testing.T) {
	out, s := redactAll(t, "a@corp.com 和 a@corp.com 以及 b@corp.com")
	parts := strings.Fields(out)
	if parts[0] != parts[2] {
		t.Errorf("same value, different placeholders: %q", out)
	}
	if parts[0] == parts[4] {
		t.Errorf("different values, same placeholder: %q", out)
	}
	if s.Summary().Hits[KindEmail] != 3 {
		t.Errorf("hits = %v, want 3 emails", s.Summary().Hits)
	}
}

func TestKindSwitchOff(t *testing.T) {
	policy := DefaultPolicy()
	policy.Enabled = true
	policy.Kinds[KindEmail] = false
	s, err := NewSession(policy)
	if err != nil {
		t.Fatal(err)
	}
	out := s.RedactText("a@corp.com 13912345678")
	if !strings.Contains(out, "a@corp.com") || strings.Contains(out, "13912345678") {
		t.Errorf("kind switch not honoured: %q", out)
	}
}

func TestInvalidPolicyFailsClosed(t *testing.T) {
	if _, err := NewSession(Policy{Enabled: true, Action: "shred"}); err == nil {
		t.Error("invalid action accepted")
	}
	if _, err := NewSession(Policy{Enabled: true, Action: ActionRedact,
		Kinds: map[Kind]bool{"fingerprint": true}}); err == nil {
		t.Error("unknown kind accepted")
	}
}

func TestStreamRestoreAcrossChunks(t *testing.T) {
	_, s := redactAll(t, "邮箱 alice@corp.com 电话 13912345678")
	redacted := s.RedactText("回复 alice@corp.com 或 13912345678 均可")
	// Split at every position: the restored stream must be identical.
	want := "回复 alice@corp.com 或 13912345678 均可"
	for cut := 1; cut < len(redacted); cut++ {
		r := s.NewStreamRestorer()
		got := r.Push(redacted[:cut]) + r.Push(redacted[cut:]) + r.Flush()
		if got != want {
			t.Fatalf("cut %d: got %q want %q (redacted %q)", cut, got, want, redacted)
		}
	}
	// Byte-at-a-time, the worst case.
	r := s.NewStreamRestorer()
	var got strings.Builder
	for i := 0; i < len(redacted); i++ {
		got.WriteString(r.Push(redacted[i : i+1]))
	}
	got.WriteString(r.Flush())
	if got.String() != want {
		t.Errorf("byte-at-a-time: got %q want %q", got.String(), want)
	}
}

func TestApplyRequestScope(t *testing.T) {
	req := &ir.ChatRequest{
		System: []ir.Block{ir.TextBlock("管理员 admin@corp.com")},
		Messages: []ir.Message{
			{Role: ir.RoleUser, Blocks: []ir.Block{
				ir.TextBlock("我的电话 13912345678"),
				{Type: ir.BlockThinking, Thinking: &ir.ThinkingBlock{
					Text: "想想 13912345678", Signature: "sig-13912345678"}},
			}},
			{Role: ir.RoleTool, Blocks: []ir.Block{
				{Type: ir.BlockToolResult, ToolResult: &ir.ToolResult{
					ToolUseID: "t1",
					Content:   []ir.Block{ir.TextBlock("文件在 /home/zhangsan/a.txt")},
				}},
			}},
			{Role: ir.RoleAssistant, ToolCalls: []ir.ToolCall{
				{ID: "c1", Name: "send", Arguments: `{"to":"bob@corp.com"}`},
			}},
		},
		Tools: []ir.ToolDef{{Name: "send", Description: "发给 bob@corp.com",
			Parameters: map[string]any{"example": "bob@corp.com"}}},
	}
	policy := DefaultPolicy()
	policy.Enabled = true
	s, err := NewSession(policy)
	if err != nil {
		t.Fatal(err)
	}
	s.ApplyRequest(req)

	if strings.Contains(req.System[0].Text, "admin@corp.com") {
		t.Error("system text not redacted")
	}
	if strings.Contains(req.Messages[0].Blocks[0].Text, "13912345678") {
		t.Error("message text not redacted")
	}
	thinking := req.Messages[0].Blocks[1].Thinking
	if thinking.Text != "想想 13912345678" || thinking.Signature != "sig-13912345678" {
		t.Errorf("thinking block touched: %+v", thinking)
	}
	toolText := req.Messages[1].Blocks[0].ToolResult.Content[0].Text
	if strings.Contains(toolText, "zhangsan") {
		t.Errorf("tool result not redacted: %q", toolText)
	}
	if strings.Contains(req.Messages[2].ToolCalls[0].Arguments, "bob@corp.com") {
		t.Error("tool call arguments not redacted")
	}
	if req.Tools[0].Description != "发给 bob@corp.com" {
		t.Error("tool definition touched")
	}
}

func TestDryRun(t *testing.T) {
	preview, hits, err := DryRun(DefaultPolicy(), "a@corp.com")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(preview, "a@corp.com") || hits[KindEmail] != 1 {
		t.Errorf("preview=%q hits=%v", preview, hits)
	}
}
