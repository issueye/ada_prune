package privacy

import (
	"regexp"
	"strings"
	"testing"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
)

var testSalt = []byte("test-salt-0123456789abcdef012345")

func redactAll(t *testing.T, text string) (string, *Session) {
	t.Helper()
	policy := DefaultPolicy()
	policy.Enabled = true
	s, err := NewSession(policy, testSalt)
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
	s, err := NewSession(policy, testSalt)
	if err != nil {
		t.Fatal(err)
	}
	out := s.RedactText("a@corp.com 13912345678")
	if !strings.Contains(out, "a@corp.com") || strings.Contains(out, "13912345678") {
		t.Errorf("kind switch not honoured: %q", out)
	}
}

func TestInvalidPolicyFailsClosed(t *testing.T) {
	if _, err := NewSession(Policy{Enabled: true, Action: "shred"}, testSalt); err == nil {
		t.Error("invalid action accepted")
	}
	if _, err := NewSession(Policy{Enabled: true, Action: ActionRedact,
		Kinds: map[Kind]bool{"fingerprint": true}}, testSalt); err == nil {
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
	s, err := NewSession(policy, testSalt)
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
	preview, hits, err := DryRun(DefaultPolicy(), "a@corp.com", testSalt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(preview, "a@corp.com") || hits[KindEmail] != 1 {
		t.Errorf("preview=%q hits=%v", preview, hits)
	}
}

var reSegPlace = regexp.MustCompile(`^redacted-[0-9a-f]{12}$`)

// A generic drive path keeps its structure: drive, separators, depth and
// final extension survive; only the segment names are replaced. Audit
// counts paths, not segments.
func TestWinPathStructurePreserved(t *testing.T) {
	text := `评审 E:\codes\go_projects\ada_work\main.go 这个文件`
	out, s := redactAll(t, text)
	redacted := strings.Fields(out)[1]
	parts := strings.Split(redacted, `\`)
	if len(parts) != 5 || parts[0] != "E:" {
		t.Fatalf("structure lost: %q", redacted)
	}
	for _, seg := range parts[1:4] {
		if !reSegPlace.MatchString(seg) {
			t.Errorf("segment not a placeholder: %q in %q", seg, redacted)
		}
	}
	if !strings.HasSuffix(parts[4], ".go") || !reSegPlace.MatchString(strings.TrimSuffix(parts[4], ".go")) {
		t.Errorf("extension not preserved: %q", parts[4])
	}
	if parts[1] == parts[2] || parts[2] == parts[3] {
		t.Errorf("distinct segments share a placeholder: %q", redacted)
	}
	for _, gone := range []string{"codes", "go_projects", "ada_work", "main"} {
		if strings.Contains(out, gone) {
			t.Errorf("%q survived in %q", gone, out)
		}
	}
	if hits := s.Summary().Hits[KindLocalPath]; hits != 1 {
		t.Errorf("local_path hits = %d, want 1 per path", hits)
	}
	if back := s.RestoreText(out); back != text {
		t.Errorf("restore mismatch: %q -> %q -> %q", text, out, back)
	}
	// The redacted form must not re-trigger detection.
	again, s2 := redactAll(t, out)
	if again != out || s2.Summary().Total() != 0 {
		t.Errorf("placeholder path re-detected: %q -> %q hits=%v", out, again, s2.Summary().Hits)
	}
}

// The same segment name maps to the same placeholder wherever it appears,
// so parent/child relations stay inferable across paths.
func TestWinPathSameSegmentSamePlaceholder(t *testing.T) {
	out, _ := redactAll(t, `E:\codes\ada_work\main.go 与 D:\other\ada_work\lib.go 及 E:\src\src\util.go`)
	fields := strings.Fields(out)
	a := strings.Split(fields[0], `\`)
	b := strings.Split(fields[2], `\`)
	c := strings.Split(fields[4], `\`)
	if a[2] != b[2] {
		t.Errorf("same segment, different placeholders: %q vs %q", fields[0], fields[2])
	}
	if c[1] != c[2] {
		t.Errorf("repeated segment in one path differs: %q", fields[4])
	}
	if a[1] == b[1] {
		t.Errorf("different segments share a placeholder: %q", out)
	}
}

// Restoration works for a whole path, a parent sub-path, a lone segment,
// and a new file joined onto a placeholder directory.
func TestWinPathRestoreForms(t *testing.T) {
	_, s := redactAll(t, `E:\codes\go_projects\ada_work\main.go`)
	redacted := s.RedactText(`E:\codes\go_projects\ada_work\main.go`)
	parts := strings.Split(redacted, `\`)

	sub := strings.Join(parts[:3], `\`)
	if got := s.RestoreText(sub); got != `E:\codes\go_projects` {
		t.Errorf("sub-path restore: %q -> %q", sub, got)
	}
	if got := s.RestoreText(parts[3]); got != "ada_work" {
		t.Errorf("segment restore: %q -> %q", parts[3], got)
	}
	joined := strings.Join(parts[:4], `\`) + `\new_file.txt`
	if got := s.RestoreText(joined); got != `E:\codes\go_projects\ada_work\new_file.txt` {
		t.Errorf("relative join restore: %q -> %q", joined, got)
	}
	if got := s.RestoreText(redacted); got != `E:\codes\go_projects\ada_work\main.go` {
		t.Errorf("whole path restore: %q -> %q", redacted, got)
	}
}

// Placeholder paths split at any byte boundary still restore in a stream.
func TestWinPathStreamRestoreAcrossChunks(t *testing.T) {
	_, s := redactAll(t, `打开 E:\codes\ada_work\main.go 并看 D:\docs\notes.md`)
	redacted := s.RedactText(`打开 E:\codes\ada_work\main.go 并看 D:\docs\notes.md`)
	want := `打开 E:\codes\ada_work\main.go 并看 D:\docs\notes.md`
	for cut := 1; cut < len(redacted); cut++ {
		r := s.NewStreamRestorer()
		got := r.Push(redacted[:cut]) + r.Push(redacted[cut:]) + r.Flush()
		if got != want {
			t.Fatalf("cut %d: got %q want %q (redacted %q)", cut, got, want, redacted)
		}
	}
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

// The JSON-escaped form inside tool arguments is redacted segment-wise
// with its double-backslash shape intact, and restores exactly —
// including a model quoting back only a parent directory.
func TestWinPathEscapedInToolArguments(t *testing.T) {
	args := `{"path":"E:\\codes\\ada_work\\main.go","cwd":"C:\\Users\\zhangsan\\Documents\\a.txt"}`
	req := &ir.ChatRequest{Messages: []ir.Message{
		{Role: ir.RoleAssistant, ToolCalls: []ir.ToolCall{
			{ID: "c1", Name: "read", Arguments: args},
		}},
	}}
	policy := DefaultPolicy()
	policy.Enabled = true
	s, err := NewSession(policy, testSalt)
	if err != nil {
		t.Fatal(err)
	}
	s.ApplyRequest(req)
	redacted := req.Messages[0].ToolCalls[0].Arguments
	for _, gone := range []string{"codes", "ada_work", "main", "zhangsan"} {
		if strings.Contains(redacted, gone) {
			t.Errorf("%q survived in %q", gone, redacted)
		}
	}
	// Escaped shape and the Users tail survive.
	if !strings.Contains(redacted, `E:\\redacted-`) || !strings.Contains(redacted, `.go"`) ||
		!strings.Contains(redacted, `C:\\Users\\redacted-`) ||
		!strings.Contains(redacted, `\\Documents\\a.txt`) {
		t.Errorf("escaped structure lost: %q", redacted)
	}
	if hits := s.Summary().Hits[KindLocalPath]; hits != 2 {
		t.Errorf("local_path hits = %d, want 2 paths", hits)
	}
	resp := &ir.ChatResponse{ToolCalls: []ir.ToolCall{
		{ID: "c2", Name: "read", Arguments: redacted},
	}}
	s.RestoreResponse(resp)
	if resp.ToolCalls[0].Arguments != args {
		t.Errorf("tool argument restore: %q -> %q", redacted, resp.ToolCalls[0].Arguments)
	}
	// A parent-directory reference in escaped form restores too.
	parent := redacted[strings.Index(redacted, `E:\\`):]
	parent = parent[:strings.Index(parent, `","cwd"`)]
	parent = parent[:strings.LastIndex(parent, `\\`)]
	if got := s.RestoreText(parent); got != `E:\\codes\\ada_work` {
		t.Errorf("escaped sub-path restore: %q -> %q", parent, got)
	}
}

// Users/home paths keep their username-only treatment.
func TestWinUserPathUnchanged(t *testing.T) {
	out, s := redactAll(t, `打开 C:\Users\zhangsan\Documents\a.txt`)
	if strings.Contains(out, "zhangsan") || !strings.Contains(out, `\Documents\a.txt`) {
		t.Errorf("user path treatment changed: %q", out)
	}
	if hits := s.Summary().Hits[KindLocalPath]; hits != 1 {
		t.Errorf("local_path hits = %d, want 1", hits)
	}
}

func TestWinPathBoundaries(t *testing.T) {
	cases := []struct {
		name string
		text string
		// substrings that must survive / must not survive redaction
		keep []string
		gone []string
	}{
		{"no extension", `E:\codes\ada_work\Makefile`, nil, []string{"codes", "ada_work", "Makefile"}},
		{"dotfile", `E:\codes\ada_work\.gitignore`, []string{`\.redacted-`}, []string{"gitignore", "ada_work"}},
		{"dotdir", `E:\codes\.git\config`, []string{`\.redacted-`}, []string{"codes", "git", "config"}},
		{"multi extension", `D:\backup\archive.tar.gz`, []string{".gz"}, []string{"backup", "archive", "tar"}},
		{"trailing punctuation", `(见 E:\codes\main.go)。`, []string{".go)。"}, []string{"codes", "main"}},
		{"quoted", `"E:\codes\main.go"`, []string{`"`}, []string{"codes", "main"}},
		{"already redacted segment", `E:\codes\redacted-abc123\main.go`, []string{"redacted-abc123"}, []string{"codes", "main"}},
		{"wildcard", `E:\codes\*.go`, []string{`\*.go`}, []string{"codes"}},
		{"parent navigation", `E:\codes\..\secret\main.go`, []string{`\..\`}, []string{"codes", "secret", "main"}},
		{"drive root file", `E:\main.go`, []string{".go"}, []string{"main"}},
		{"trailing separator", `E:\codes\ada_work\`, []string{`\`}, []string{"codes", "ada_work"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, s := redactAll(t, tc.text)
			for _, keep := range tc.keep {
				if !strings.Contains(out, keep) {
					t.Errorf("%q lost in %q -> %q", keep, tc.text, out)
				}
			}
			for _, gone := range tc.gone {
				if strings.Contains(out, gone) {
					t.Errorf("%q survived in %q -> %q", gone, tc.text, out)
				}
			}
			if back := s.RestoreText(out); back != tc.text {
				t.Errorf("restore mismatch: %q -> %q -> %q", tc.text, out, back)
			}
		})
	}
}

// UNC paths are a known uncovered boundary: no drive letter, no match.
func TestUNCPathNotCovered(t *testing.T) {
	text := `\\fileserver\teamshare\report.docx`
	out, s := redactAll(t, text)
	if out != text || s.Summary().Total() != 0 {
		t.Errorf("UNC handling changed: %q -> %q hits=%v", text, out, s.Summary().Hits)
	}
}

func TestDryRunPath(t *testing.T) {
	preview, hits, err := DryRun(DefaultPolicy(), `E:\codes\ada_work\main.go`, testSalt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(preview, "ada_work") || !strings.HasSuffix(preview, ".go") ||
		hits[KindLocalPath] != 1 {
		t.Errorf("preview=%q hits=%v", preview, hits)
	}
}

// Same salt, same placeholders across sessions (the prompt-cache
// property); a different salt changes every placeholder.
func TestPlaceholderStableAcrossSessions(t *testing.T) {
	text := `联系 alice@corp.com，文件 E:\codes\ada_work\main.go，电话 13912345678`
	first, _ := redactAll(t, text)
	second, _ := redactAll(t, text)
	if first != second {
		t.Errorf("same salt, different placeholders:\n%q\n%q", first, second)
	}
	policy := DefaultPolicy()
	policy.Enabled = true
	other, err := NewSession(policy, []byte("other-salt-0123456789abcdef01234"))
	if err != nil {
		t.Fatal(err)
	}
	if got := other.RedactText(text); got == first {
		t.Errorf("different salt, same placeholders: %q", got)
	}
	// Dry-run under the same salt matches a real session byte-for-byte.
	preview, _, err := DryRun(DefaultPolicy(), text, testSalt)
	if err != nil {
		t.Fatal(err)
	}
	if preview != first {
		t.Errorf("dry-run preview differs from session:\n%q\n%q", preview, first)
	}
}

func TestNewSessionRejectsShortSalt(t *testing.T) {
	policy := DefaultPolicy()
	policy.Enabled = true
	for _, salt := range [][]byte{nil, []byte("short")} {
		if _, err := NewSession(policy, salt); err == nil {
			t.Errorf("salt %q accepted", salt)
		}
	}
}
