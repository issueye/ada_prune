package codec

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/learningdog1/ada_prune/internal/gateway/ir"
)

// wireCall is one client-visible tool call reassembled from a stream,
// whichever protocol carried it.
type wireCall struct {
	id   string
	name string
	args string
}

func encodeToolStream(t *testing.T, protocol ir.Protocol, chunks []*ir.StreamChunk) string {
	t.Helper()
	c := MustGet(protocol)
	var buf bytes.Buffer
	enc := c.NewStreamEncoder(&buf)
	all := append([]*ir.StreamChunk{{Kind: ir.ChunkStart, ID: "resp_1", Model: "m"}}, chunks...)
	all = append(all,
		&ir.StreamChunk{Kind: ir.ChunkFinish, FinishReason: ir.FinishToolCalls},
		&ir.StreamChunk{Kind: ir.ChunkDone},
	)
	for _, chunk := range all {
		if err := enc.Write(chunk); err != nil {
			t.Fatalf("%s encode: %v", protocol, err)
		}
	}
	if err := enc.Close(); err != nil {
		t.Fatalf("%s close: %v", protocol, err)
	}
	return buf.String()
}

// wireCalls reassembles the calls a client would record from one stream.
func wireCalls(t *testing.T, protocol ir.Protocol, wire string) []wireCall {
	t.Helper()
	switch protocol {
	case ir.ProtoOpenAIChat:
		var order []int
		byIndex := map[int]*wireCall{}
		idsByIndex := map[int]map[string]bool{}
		for _, d := range chatWireToolDeltas(t, wire) {
			call, ok := byIndex[d.Index]
			if !ok {
				call = &wireCall{}
				byIndex[d.Index] = call
				idsByIndex[d.Index] = map[string]bool{}
				order = append(order, d.Index)
			}
			if d.ID != "" {
				idsByIndex[d.Index][d.ID] = true
				call.id = d.ID
			}
			if call.name == "" {
				call.name = d.Function.Name
			}
			call.args += d.Function.Arguments
		}
		out := make([]wireCall, 0, len(order))
		for _, index := range order {
			if len(idsByIndex[index]) > 1 {
				t.Errorf("chat index %d carried several ids %v", index, idsByIndex[index])
			}
			out = append(out, *byIndex[index])
		}
		return out
	case ir.ProtoAnthropic:
		var out []wireCall
		byBlock := map[int]int{}
		for _, payload := range ssePayloads(t, wire) {
			switch payload["type"] {
			case "content_block_start":
				block, _ := payload["content_block"].(map[string]any)
				if block["type"] != "tool_use" {
					continue
				}
				index := int(payload["index"].(float64))
				byBlock[index] = len(out)
				out = append(out, wireCall{
					id:   stringOf(block["id"]),
					name: stringOf(block["name"]),
				})
			case "content_block_delta":
				delta, _ := payload["delta"].(map[string]any)
				if delta["type"] != "input_json_delta" {
					continue
				}
				index := int(payload["index"].(float64))
				if at, ok := byBlock[index]; ok {
					out[at].args += stringOf(delta["partial_json"])
				}
			}
		}
		return out
	default: // responses
		var out []wireCall
		byItem := map[string]int{}
		for _, payload := range ssePayloads(t, wire) {
			switch payload["type"] {
			case "response.output_item.added":
				item, _ := payload["item"].(map[string]any)
				if item["type"] != "function_call" {
					continue
				}
				byItem[stringOf(item["id"])] = len(out)
				out = append(out, wireCall{
					id:   stringOf(item["call_id"]),
					name: stringOf(item["name"]),
				})
			case "response.function_call_arguments.delta":
				if at, ok := byItem[stringOf(payload["item_id"])]; ok {
					out[at].args += stringOf(payload["delta"])
				}
			}
		}
		return out
	}
}

func ssePayloads(t *testing.T, wire string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(wire, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &payload); err != nil {
			t.Fatalf("wire frame is not valid JSON: %v\n%s", err, line)
		}
		out = append(out, payload)
	}
	return out
}

// TestStreamToolCallIDsAreAlwaysUsable is the regression suite for clients
// whose session format rejects an empty or duplicated tool call id: whatever
// identity the upstream fragments carry, every protocol's wire must present
// calls with non-empty, unique, stable ids and unmixed arguments.
func TestStreamToolCallIDsAreAlwaysUsable(t *testing.T) {
	cases := []struct {
		name   string
		chunks []*ir.StreamChunk
		want   []wireCall // id checked separately: non-empty and unique
	}{
		{
			name: "no id, fragmented",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolName: "read", ArgsDelta: `{"pa`},
				{Kind: ir.ChunkToolCall, ArgsDelta: `th":"a"}`},
			},
			want: []wireCall{{name: "read", args: `{"path":"a"}`}},
		},
		{
			name: "two complete calls, no ids",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolName: "read", ArgsComplete: `{"path":"a"}`},
				{Kind: ir.ChunkToolCall, ToolName: "read", ArgsComplete: `{"path":"b"}`},
			},
			want: []wireCall{
				{name: "read", args: `{"path":"a"}`},
				{name: "read", args: `{"path":"b"}`},
			},
		},
		{
			name: "two calls, no ids, reused index",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolName: "read", ArgsDelta: `{"path":"a"}`},
				{Kind: ir.ChunkToolCall, ToolName: "read", ArgsDelta: `{"path":"b"}`},
			},
			want: []wireCall{
				{name: "read", args: `{"path":"a"}`},
				{name: "read", args: `{"path":"b"}`},
			},
		},
		{
			name: "duplicate id, complete calls",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolCallID: "dup", ToolName: "read", ArgsComplete: `{"path":"a"}`},
				{Kind: ir.ChunkToolCall, ToolCallID: "dup", ToolName: "read", ArgsComplete: `{"path":"b"}`},
			},
			want: []wireCall{
				{name: "read", args: `{"path":"a"}`},
				{name: "read", args: `{"path":"b"}`},
			},
		},
		{
			name: "duplicate id, fragmented calls",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolCallID: "dup", ToolName: "read", ArgsDelta: `{"path":"a"}`},
				{Kind: ir.ChunkToolCall, ToolCallID: "dup", ToolName: "write", ArgsDelta: `{"path":"b"}`},
			},
			want: []wireCall{
				{name: "read", args: `{"path":"a"}`},
				{name: "write", args: `{"path":"b"}`},
			},
		},
		{
			name: "phantom frame dropped",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall},
				{Kind: ir.ChunkToolCall, ToolName: "read", ArgsComplete: `{"path":"a"}`},
			},
			want: []wireCall{{name: "read", args: `{"path":"a"}`}},
		},
		{
			name: "name arrives after arguments",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ArgsDelta: `{"pa`},
				{Kind: ir.ChunkToolCall, ToolName: "read", ArgsDelta: `th":"a"}`},
			},
			want: []wireCall{{name: "read", args: `{"path":"a"}`}},
		},
		{
			name: "nameless call dropped",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolCallID: "call_x", ArgsDelta: `{"path":"a"}`},
			},
			want: nil,
		},
		{
			name: "name only, no arguments",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolCallID: "call_1", ToolName: "read"},
			},
			want: []wireCall{{name: "read", args: `{}`}},
		},
		{
			name: "held-back tail after complete call",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ToolCallID: "call_1", ToolName: "read", ArgsComplete: `{"path":"a"`},
				{Kind: ir.ChunkToolCall, ToolCallID: "call_1", ToolName: "read", ArgsDelta: `}`},
			},
			want: []wireCall{{name: "read", args: `{"path":"a"}`}},
		},
		{
			name: "nameless call then named call",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, ArgsDelta: `{"path":"x"}`},
				{Kind: ir.ChunkToolCall, Index: 1, ToolName: "read", ArgsComplete: `{"path":"a"}`},
			},
			want: []wireCall{{name: "read", args: `{"path":"a"}`}},
		},
		{
			name: "parallel interleaved",
			chunks: []*ir.StreamChunk{
				{Kind: ir.ChunkToolCall, Index: 0, ToolCallID: "call_a", ToolName: "read", ArgsDelta: `{"pa`},
				{Kind: ir.ChunkToolCall, Index: 1, ToolCallID: "call_b", ToolName: "write", ArgsDelta: `{"x`},
				{Kind: ir.ChunkToolCall, Index: 0, ArgsDelta: `th":"a"}`},
				{Kind: ir.ChunkToolCall, Index: 1, ArgsDelta: `":1}`},
			},
			want: []wireCall{
				{name: "read", args: `{"path":"a"}`},
				{name: "write", args: `{"x":1}`},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, protocol := range testProtocols() {
				wire := encodeToolStream(t, protocol, tc.chunks)
				got := wireCalls(t, protocol, wire)
				if len(got) != len(tc.want) {
					t.Fatalf("%s: %d calls %v, want %d\nwire:\n%s",
						protocol, len(got), got, len(tc.want), wire)
				}
				ids := map[string]bool{}
				for i, call := range got {
					if call.id == "" {
						t.Errorf("%s call %d has an empty id\nwire:\n%s", protocol, i, wire)
					}
					if ids[call.id] {
						t.Errorf("%s call %d reuses id %q", protocol, i, call.id)
					}
					ids[call.id] = true
					if call.name != tc.want[i].name || call.args != tc.want[i].args {
						t.Errorf("%s call %d = %+v, want name/args of %+v",
							protocol, i, call, tc.want[i])
					}
				}
			}
		})
	}
}

// TestStreamLateArrivingIDKeepsWireID: fragments start with no id, so the
// client is given a synthesised one; when the upstream's real id shows up on
// a later fragment the wire id must not change under the client.
func TestStreamLateArrivingIDKeepsWireID(t *testing.T) {
	chunks := []*ir.StreamChunk{
		{Kind: ir.ChunkToolCall, ToolName: "read", ArgsDelta: `{"pa`},
		{Kind: ir.ChunkToolCall, ToolCallID: "call_real", ArgsDelta: `th":"a"}`},
	}
	for _, protocol := range testProtocols() {
		wire := encodeToolStream(t, protocol, chunks)
		got := wireCalls(t, protocol, wire)
		if len(got) != 1 {
			t.Fatalf("%s: calls %v, want one\nwire:\n%s", protocol, got, wire)
		}
		if got[0].id == "" || got[0].id == "call_real" {
			t.Errorf("%s: wire id %q, want the synthesised id kept", protocol, got[0].id)
		}
		if got[0].args != `{"path":"a"}` {
			t.Errorf("%s: args %q", protocol, got[0].args)
		}
	}
}

// TestStreamNamelessCallFixesFinish: when the only call is dropped for
// having no name, the finish must not claim tool_calls.
func TestStreamNamelessCallFixesFinish(t *testing.T) {
	chunks := []*ir.StreamChunk{
		{Kind: ir.ChunkToolCall, ArgsDelta: `{"path":"a"}`},
	}
	chat := encodeToolStream(t, ir.ProtoOpenAIChat, chunks)
	if !strings.Contains(chat, `"finish_reason":"stop"`) {
		t.Errorf("chat finish should fall back to stop:\n%s", chat)
	}
	anthropic := encodeToolStream(t, ir.ProtoAnthropic, chunks)
	if !strings.Contains(anthropic, `"stop_reason":"end_turn"`) {
		t.Errorf("anthropic stop_reason should fall back to end_turn:\n%s", anthropic)
	}
	responses := encodeToolStream(t, ir.ProtoOpenAIResponses, chunks)
	if strings.Contains(responses, "function_call") {
		t.Errorf("responses should carry no function_call item:\n%s", responses)
	}
}

// TestEncodeResponseToolCallIDs covers the non-streaming encoders: empty
// ids synthesised, duplicates renamed, nameless calls dropped.
func TestEncodeResponseToolCallIDs(t *testing.T) {
	resp := &ir.ChatResponse{
		Model:        "m",
		FinishReason: ir.FinishToolCalls,
		ToolCalls: []ir.ToolCall{
			{ID: "", Name: "read", Arguments: `{"path":"a"}`},
			{ID: "dup", Name: "write", Arguments: `{"path":"b"}`},
			{ID: "dup", Name: "edit", Arguments: `{"path":"c"}`},
			{ID: "call_x", Name: "", Arguments: `{"path":"d"}`},
		},
	}
	for _, protocol := range testProtocols() {
		body, err := MustGet(protocol).EncodeResponse(resp)
		if err != nil {
			t.Fatalf("%s encode: %v", protocol, err)
		}
		decoded, err := MustGet(protocol).DecodeResponse(body)
		if err != nil {
			t.Fatalf("%s decode own response: %v", protocol, err)
		}
		if len(decoded.ToolCalls) != 3 {
			t.Fatalf("%s: %d calls %v, want 3 (nameless dropped)",
				protocol, len(decoded.ToolCalls), decoded.ToolCalls)
		}
		ids := map[string]bool{}
		for i, tc := range decoded.ToolCalls {
			if tc.ID == "" {
				t.Errorf("%s call %d has an empty id", protocol, i)
			}
			if ids[tc.ID] {
				t.Errorf("%s call %d reuses id %q", protocol, i, tc.ID)
			}
			ids[tc.ID] = true
		}
		if decoded.ToolCalls[1].ID != "dup" {
			t.Errorf("%s: first dup call id = %q, want it kept", protocol, decoded.ToolCalls[1].ID)
		}
	}
}

// TestEncodeResponseNamelessOnlyFixesFinish: a response whose only call is
// nameless must not finish as tool_calls.
func TestEncodeResponseNamelessOnlyFixesFinish(t *testing.T) {
	resp := &ir.ChatResponse{
		Model:        "m",
		FinishReason: ir.FinishToolCalls,
		Blocks:       []ir.Block{ir.TextBlock("done")},
		ToolCalls:    []ir.ToolCall{{ID: "call_x", Name: "", Arguments: `{}`}},
	}
	chat, err := MustGet(ir.ProtoOpenAIChat).EncodeResponse(resp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(chat), `"finish_reason":"stop"`) ||
		strings.Contains(string(chat), "tool_calls") {
		t.Errorf("chat response should finish stop with no tool_calls: %s", chat)
	}
	anthropic, err := MustGet(ir.ProtoAnthropic).EncodeResponse(resp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(anthropic), `"stop_reason":"end_turn"`) ||
		strings.Contains(string(anthropic), "tool_use") {
		t.Errorf("anthropic response should end_turn with no tool_use: %s", anthropic)
	}
	responses, err := MustGet(ir.ProtoOpenAIResponses).EncodeResponse(resp)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(responses), "function_call") {
		t.Errorf("responses response should carry no function_call: %s", responses)
	}
}

// TestRepairToolCallHistory covers histories already polluted with empty or
// duplicated ids, per downstream protocol.
func TestRepairToolCallHistory(t *testing.T) {
	t.Run("chat empty ids pair up", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIChat, `{
			"model":"m","messages":[
				{"role":"user","content":"hi"},
				{"role":"assistant","content":null,"tool_calls":[
					{"id":"","type":"function","function":{"name":"read","arguments":"{}"}}]},
				{"role":"tool","tool_call_id":"","content":"done"},
				{"role":"user","content":"next"}
			]}`)
		call, result := historyPair(t, req)
		if call.ID == "" || result.ToolCallID != call.ID {
			t.Fatalf("call id %q, result id %q, want equal and non-empty", call.ID, result.ToolCallID)
		}
		if result.Name != "read" {
			t.Errorf("result name = %q, want it filled from the call", result.Name)
		}
	})

	t.Run("chat duplicate ids pair in order", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIChat, `{
			"model":"m","messages":[
				{"role":"assistant","content":null,"tool_calls":[
					{"id":"dup","type":"function","function":{"name":"read","arguments":"{}"}},
					{"id":"dup","type":"function","function":{"name":"write","arguments":"{}"}}]},
				{"role":"tool","tool_call_id":"dup","content":"first"},
				{"role":"tool","tool_call_id":"dup","content":"second"}
			]}`)
		var calls []ir.ToolCall
		var results []ir.Message
		for _, m := range req.Messages {
			calls = append(calls, m.ToolCalls...)
			if m.Role == ir.RoleTool {
				results = append(results, m)
			}
		}
		if len(calls) != 2 || len(results) != 2 {
			t.Fatalf("calls %v results %v", calls, results)
		}
		if calls[0].ID == calls[1].ID {
			t.Fatalf("duplicate call ids survived: %v", calls)
		}
		if results[0].ToolCallID != calls[0].ID || results[1].ToolCallID != calls[1].ID {
			t.Fatalf("results paired out of order: calls %v, results %q/%q",
				calls, results[0].ToolCallID, results[1].ToolCallID)
		}
	})

	t.Run("mismatched result id pairs by order", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIChat, `{
			"model":"m","messages":[
				{"role":"assistant","content":null,"tool_calls":[
					{"id":"call_a","type":"function","function":{"name":"read","arguments":"{}"}}]},
				{"role":"tool","tool_call_id":"something_else","content":"done"}
			]}`)
		_, result := historyPair(t, req)
		if result.ToolCallID != "call_a" {
			t.Fatalf("result id = %q, want call_a", result.ToolCallID)
		}
	})

	t.Run("orphan result degrades to text", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIChat, `{
			"model":"m","messages":[
				{"role":"user","content":"hi"},
				{"role":"tool","tool_call_id":"ghost","content":"precious output"}
			]}`)
		for _, m := range req.Messages {
			if m.Role == ir.RoleTool {
				t.Fatalf("orphan tool message survived: %+v", req.Messages)
			}
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role != ir.RoleUser || !strings.Contains(last.Text(), "precious output") {
			t.Fatalf("orphan content lost: %+v", last)
		}
	})

	t.Run("second answer to one call degrades", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIChat, `{
			"model":"m","messages":[
				{"role":"assistant","content":null,"tool_calls":[
					{"id":"call_1","type":"function","function":{"name":"read","arguments":"{}"}}]},
				{"role":"tool","tool_call_id":"call_1","content":"first"},
				{"role":"tool","tool_call_id":"call_1","content":"second"}
			]}`)
		tools := 0
		for _, m := range req.Messages {
			if m.Role == ir.RoleTool {
				tools++
				if m.Text() != "first" {
					t.Errorf("kept tool result = %q, want first", m.Text())
				}
			}
		}
		if tools != 1 {
			t.Fatalf("%d tool messages, want 1: %+v", tools, req.Messages)
		}
		if !strings.Contains(req.Messages[len(req.Messages)-1].Text(), "second") {
			t.Fatalf("second result content lost: %+v", req.Messages)
		}
	})

	t.Run("nameless history call dropped, result kept as text", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIChat, `{
			"model":"m","messages":[
				{"role":"assistant","content":null,"tool_calls":[
					{"id":"call_x","type":"function","function":{"name":"","arguments":"{}"}}]},
				{"role":"tool","tool_call_id":"call_x","content":"output"}
			]}`)
		for _, m := range req.Messages {
			if len(m.ToolCalls) > 0 || m.Role == ir.RoleTool {
				t.Fatalf("nameless call or its tool message survived: %+v", req.Messages)
			}
		}
		if !strings.Contains(req.Messages[len(req.Messages)-1].Text(), "output") {
			t.Fatalf("result content lost: %+v", req.Messages)
		}
	})

	t.Run("anthropic empty ids pair up", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoAnthropic, `{
			"model":"m","max_tokens":100,"messages":[
				{"role":"assistant","content":[
					{"type":"tool_use","id":"","name":"read","input":{}}]},
				{"role":"user","content":[
					{"type":"tool_result","tool_use_id":"","content":"done"}]}
			]}`)
		call, result := historyPair(t, req)
		if call.ID == "" || result.ToolCallID != call.ID {
			t.Fatalf("call id %q, result id %q", call.ID, result.ToolCallID)
		}
	})

	t.Run("responses empty ids pair up", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIResponses, `{
			"model":"m","input":[
				{"type":"function_call","call_id":"","name":"read","arguments":"{}"},
				{"type":"function_call_output","call_id":"","output":"done"}
			]}`)
		call, result := historyPair(t, req)
		if call.ID == "" || result.ToolCallID != call.ID {
			t.Fatalf("call id %q, result id %q", call.ID, result.ToolCallID)
		}
	})

	t.Run("well-formed history untouched", func(t *testing.T) {
		req := decodeRequest(t, ir.ProtoOpenAIChat, `{
			"model":"m","messages":[
				{"role":"user","content":"hi"},
				{"role":"assistant","content":null,"tool_calls":[
					{"id":"call_1","type":"function","function":{"name":"read","arguments":"{}"}}]},
				{"role":"tool","tool_call_id":"call_1","name":"read","content":"done"}
			]}`)
		call, result := historyPair(t, req)
		if call.ID != "call_1" || result.ToolCallID != "call_1" || result.Name != "read" {
			t.Fatalf("history rewritten: call %+v result %+v", call, result)
		}
		if len(req.Warnings) != 0 {
			t.Fatalf("warnings on clean history: %v", req.Warnings)
		}
	})
}

func decodeRequest(t *testing.T, protocol ir.Protocol, body string) *ir.ChatRequest {
	t.Helper()
	req, err := MustGet(protocol).DecodeRequest([]byte(body))
	if err != nil {
		t.Fatalf("%s decode: %v", protocol, err)
	}
	return req
}

// historyPair returns the single tool call and tool result of a history.
func historyPair(t *testing.T, req *ir.ChatRequest) (ir.ToolCall, ir.Message) {
	t.Helper()
	var call *ir.ToolCall
	var result *ir.Message
	for i, m := range req.Messages {
		if len(m.ToolCalls) > 0 {
			call = &req.Messages[i].ToolCalls[0]
		}
		if m.Role == ir.RoleTool {
			result = &req.Messages[i]
		}
	}
	if call == nil || result == nil {
		t.Fatalf("history lacks a call/result pair: %+v", req.Messages)
	}
	return *call, *result
}
