package codec

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/issueye/ada_prune/internal/gateway/ir"
)

// P34 conformance: response_format must survive Chat <-> Responses
// conversion in both directions, land in the IR from Anthropic
// output_config, and warn (never silently drop) where it cannot be kept.

const chatSchemaBody = `{"model":"m","messages":[{"role":"user","content":"hi"}],
	"response_format":{"type":"json_schema","json_schema":{"name":"answer","description":"d",
	"strict":true,"schema":{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}}}}`

const responsesSchemaBody = `{"model":"m","input":"hi",
	"text":{"format":{"type":"json_schema","name":"answer","strict":false,
	"schema":{"type":"object","properties":{"a":{"type":"string"}}}}}}`

func TestResponseFormatChatToResponses(t *testing.T) {
	out, err := ConvertRequest(ir.ProtoOpenAIChat, ir.ProtoOpenAIResponses, []byte(chatSchemaBody))
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	var got struct {
		Text struct {
			Format struct {
				Type   string         `json:"type"`
				Name   string         `json:"name"`
				Strict *bool          `json:"strict"`
				Schema map[string]any `json:"schema"`
			} `json:"format"`
		} `json:"text"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal %s: %v", out, err)
	}
	f := got.Text.Format
	if f.Type != "json_schema" || f.Name != "answer" || f.Strict == nil || !*f.Strict {
		t.Fatalf("format = %+v, want json_schema/answer/strict", f)
	}
	if f.Schema["type"] != "object" {
		t.Fatalf("schema = %v", f.Schema)
	}
}

func TestResponseFormatResponsesToChat(t *testing.T) {
	out, err := ConvertRequest(ir.ProtoOpenAIResponses, ir.ProtoOpenAIChat, []byte(responsesSchemaBody))
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	var got struct {
		ResponseFormat struct {
			Type       string `json:"type"`
			JSONSchema struct {
				Name   string         `json:"name"`
				Strict *bool          `json:"strict"`
				Schema map[string]any `json:"schema"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal %s: %v", out, err)
	}
	rf := got.ResponseFormat
	if rf.Type != "json_schema" || rf.JSONSchema.Name != "answer" ||
		rf.JSONSchema.Strict == nil || *rf.JSONSchema.Strict {
		t.Fatalf("response_format = %+v", rf)
	}
}

func TestResponseFormatJSONObjectRoundTrip(t *testing.T) {
	body := `{"model":"m","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"json_object"}}`
	out, err := ConvertRequest(ir.ProtoOpenAIChat, ir.ProtoOpenAIChat, []byte(body))
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if !strings.Contains(string(out), `"response_format":{"type":"json_object"}`) {
		t.Fatalf("json_object lost: %s", out)
	}
}

func TestResponseFormatAnthropicInAndWarnOut(t *testing.T) {
	body := `{"model":"m","max_tokens":64,"messages":[{"role":"user","content":"hi"}],
		"output_config":{"format":{"type":"json_schema","name":"answer",
		"schema":{"type":"object","properties":{"a":{"type":"string"}}}}}}`
	codec, err := Get(ir.ProtoAnthropic)
	if err != nil {
		t.Fatal(err)
	}
	req, err := codec.DecodeRequest([]byte(body))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !req.ResponseFormat.Constrained() || req.ResponseFormat.Name != "answer" {
		t.Fatalf("IR format = %+v", req.ResponseFormat)
	}
	// Encoding back to Anthropic cannot keep it: that must warn, not vanish.
	if _, err := codec.EncodeRequest(req); err != nil {
		t.Fatalf("encode: %v", err)
	}
	found := false
	for _, w := range req.Warnings {
		if strings.Contains(w, "response format") {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings = %v, want a response-format warning", req.Warnings)
	}
}

func TestResponseFormatUnknownTypeWarns(t *testing.T) {
	body := `{"model":"m","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"yaml"}}`
	codec, err := Get(ir.ProtoOpenAIChat)
	if err != nil {
		t.Fatal(err)
	}
	req, err := codec.DecodeRequest([]byte(body))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if req.ResponseFormat != nil {
		t.Fatalf("format = %+v, want nil for unknown type", req.ResponseFormat)
	}
	if len(req.Warnings) != 1 || !strings.Contains(req.Warnings[0], "yaml") {
		t.Fatalf("warnings = %v, want the dropped type named", req.Warnings)
	}
}
