package acp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	promptChunkSize = 128 << 10
	futureUpdate    = `{"sessionUpdate":"future_update","payload":{"visible":true}}`
	futureContent   = `{"type":"future_content","text":{"parts":["one"]}}`
	futureTool      = `{"type":"future_tool_content","content":["one"]}`
)

func init() { fakeAgentModes["prompt-updates"] = fakePromptUpdates }

func fakePromptUpdates(w *testWire) error {
	msg, err := expectSessionRequest(w, "session/prompt", func(p map[string]json.RawMessage) bool {
		var blocks []ContentBlock
		return string(p["sessionId"]) == `"live"` && json.Unmarshal(p["prompt"], &blocks) == nil &&
			reflect.DeepEqual(blocks, []ContentBlock{TextBlock("prompt")})
	})
	if err != nil {
		return err
	}
	large := testJSON(map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       TextBlock(strings.Repeat("x", promptChunkSize)),
	})
	for _, update := range []string{
		string(large),
		`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"thinking","data":{"futureField":3}}}`,
		`{"sessionUpdate":"tool_call","toolCallId":"tool","title":"Editing file","kind":"edit","rawInput":{"arg":true},` +
			`"content":[{"type":"content","content":{"type":"text","text":"details"}},` +
			`{"type":"diff","path":"file.go","oldText":"old","newText":"new","content":["future"]},` +
			`{"type":"terminal","terminalId":"terminal"},` + futureTool + `],"locations":[{"path":"file.go","line":7}]}`,
		`{"sessionUpdate":"tool_call_update","toolCallId":"tool","title":"","status":"completed","content":[],"rawOutput":null}`,
		`{"sessionUpdate":"plan","entries":[{"content":"Add tests","priority":"high","status":"in_progress"}]}`,
		`{"sessionUpdate":"available_commands_update","availableCommands":[{"name":"explain","description":"Explain a file","input":{"hint":"file"}}]}`,
		`{"sessionUpdate":"current_mode_update","currentModeId":"build"}`,
		`{"sessionUpdate":"config_option_update","configOptions":[{"id":"memory","name":"Memory","type":"boolean","currentValue":true,"options":{"future":3}}]}`,
		`{"sessionUpdate":"session_info_update","title":null}`,
		`{"sessionUpdate":"session_info_update","updatedAt":"2026-12-02T12:00:00Z"}`,
		`{"sessionUpdate":"usage_update","used":11720,"size":1048576}`,
		`{"sessionUpdate":"usage_update","used":4294967296,"size":8589934592,"cost":{"amount":0.125,"currency":"USD"}}`,
		`{"sessionUpdate":"usage_update","used":0,"size":0,"cost":null}`,
		futureUpdate,
		`{"sessionUpdate":"agent_message_chunk","content":` + futureContent + `}`,
	} {
		params := testJSON(map[string]any{"sessionId": "live", "update": json.RawMessage(update)})
		if err := w.send(testMessage{Method: "session/update", Params: params}); err != nil {
			return err
		}
	}
	result := json.RawMessage(`{"stopReason":"end_turn"}`)
	if err := w.send(testMessage{ID: msg.ID, Result: result}); err != nil {
		return err
	}
	msg, err = expectSessionRequest(w, "session/prompt", func(p map[string]json.RawMessage) bool {
		return string(p["sessionId"]) == `"live"` && string(p["prompt"]) == "[]"
	})
	if err != nil {
		return err
	}
	return w.send(testMessage{ID: msg.ID, Result: result})
}

type recordingUpdateClient struct {
	Client
	updates chan SessionNotification
}

func (c *recordingUpdateClient) SessionUpdate(n SessionNotification) { c.updates <- n }

func nextUpdate(t *testing.T, c *recordingUpdateClient) SessionNotification {
	t.Helper()
	select {
	case update := <-c.updates:
		return update
	case <-time.After(5 * time.Second):
		t.Fatal("waiting for session update")
		return SessionNotification{}
	}
}

func TestPromptUpdates(t *testing.T) {
	client := &recordingUpdateClient{updates: make(chan SessionNotification, 16)}
	conn, ctx := startSessionFixture(t, "prompt-updates", client)
	stop, err := conn.Prompt(ctx, "live", []ContentBlock{TextBlock("prompt")})
	if err != nil || stop != StopEndTurn {
		t.Fatalf("Prompt = %q, %v", stop, err)
	}
	line, oldText := 7, "old"
	status, title := "completed", ""
	updatedAt := "2026-12-02T12:00:00Z"
	want := []Update{
		UpdateMessageChunk{Role: "agent", Content: TextBlock(strings.Repeat("x", promptChunkSize))},
		UpdateMessageChunk{Role: "thought", Content: TextBlock("thinking")},
		UpdateToolCall{
			ToolCallID: "tool", Title: "Editing file", Kind: "edit", Status: "pending",
			Content: []ToolCallContent{
				{Type: "content", Content: &ContentBlock{Type: "text", Text: "details"}},
				{Type: "diff", Path: "file.go", OldText: &oldText, NewText: "new"},
				{Type: "terminal", TerminalID: "terminal"},
				{Type: "future_tool_content", Raw: json.RawMessage(futureTool)},
			},
			Locations: []ToolCallLocation{{Path: "file.go", Line: &line}}, RawInput: json.RawMessage(`{"arg":true}`),
		},
		UpdateToolCallUpdate{ToolCallID: "tool", Title: &title, Status: &status, Content: &[]ToolCallContent{}, RawOutput: json.RawMessage("null")},
		UpdatePlan{Entries: []PlanEntry{{Content: "Add tests", Priority: "high", Status: "in_progress"}}},
		UpdateAvailableCommands{Commands: []Command{{Name: "explain", Description: "Explain a file", InputHint: "file"}}},
		UpdateCurrentMode{ModeID: "build"},
		UpdateConfigOptions{Options: []ConfigOption{{ID: "memory", Name: "Memory", Type: "boolean", CurrentValue: true}}},
		UpdateSessionInfo{HasTitle: true},
		UpdateSessionInfo{HasUpdatedAt: true, UpdatedAt: &updatedAt},
		UpdateUsage{Used: 11720, Size: 1048576},
		UpdateUsage{Used: 4294967296, Size: 8589934592, Cost: &UsageCost{Amount: 0.125, Currency: "USD"}},
		UpdateUsage{},
		UpdateUnknown{Kind: "future_update", Raw: json.RawMessage(futureUpdate)},
		UpdateMessageChunk{Role: "agent", Content: ContentBlock{Type: "future_content", Raw: json.RawMessage(futureContent)}},
	}
	for index, expected := range want {
		update := nextUpdate(t, client)
		if update.SessionID != "live" || !reflect.DeepEqual(update.Update, expected) {
			if index == 0 {
				t.Fatalf("update 0 = %T, want a %d-byte agent chunk", update.Update, promptChunkSize)
			}
			t.Fatalf("update %d = %+v, want %+v", index, update, expected)
		}
	}
	if stop, err := conn.Prompt(ctx, "live", nil); err != nil || stop != StopEndTurn {
		t.Fatalf("empty Prompt = %q, %v", stop, err)
	}
}

func TestUsageUpdateRejectsMalformedFields(t *testing.T) {
	for _, update := range []json.RawMessage{
		json.RawMessage(`{"sessionUpdate":"usage_update","used":1}`),
		json.RawMessage(`{"sessionUpdate":"usage_update","used":-1,"size":1}`),
		json.RawMessage(`{"sessionUpdate":"usage_update","used":1,"size":1,"cost":{"currency":"USD"}}`),
	} {
		if _, err := decodeSessionUpdate(update); err == nil {
			t.Fatalf("accepted malformed usage update %s", update)
		}
	}
}
