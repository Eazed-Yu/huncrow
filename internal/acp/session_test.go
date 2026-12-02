package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

const sessionConfigOptions = `[
	{"id":"model","name":"Model","category":"model","type":"select","currentValue":"small","options":[
		{"group":"local","name":"Local","options":[{"value":"small","name":"Small"}]},
		{"group":"hosted","name":"Hosted","options":[{"value":"large","name":"Large","description":"Longer context"}]}
	]},
	{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"build","options":[{"value":"build","name":"Build"}]},
	{"id":"memory","name":"Memory","type":"boolean","currentValue":false}
]`

func init() {
	fakeAgentInitialize["session-protocol"] = json.RawMessage(`{
		"protocolVersion":1,
		"agentInfo":{"name":"fixture","title":"Test Agent","version":"0.1"},
		"agentCapabilities":{
			"loadSession":true,"promptCapabilities":{"image":true,"embeddedContext":true},
			"mcpCapabilities":{"http":true,"sse":true},
			"sessionCapabilities":{"additionalDirectories":{},"list":{},"systemPrompt":{"mode":{"override":{}}}}
		},
		"authMethods":[
			{"id":"terminal-login","name":"Terminal login","type":"terminal","args":["--login"],"env":{"AUTH":"interactive"}},
			{"id":"agent-login","name":"Agent login"}
		]
	}`)
	fakeAgentModes["session-protocol"] = fakeSessionProtocol
	fakeAgentInitialize["session-null-directories"] = json.RawMessage(`{
		"protocolVersion":1,"agentCapabilities":{"sessionCapabilities":{"additionalDirectories":null}}
	}`)
	fakeAgentModes["session-null-directories"] = fakeNewSessionWithoutDirectories
	fakeAgentModes["session-absent-directories"] = fakeNewSessionWithoutDirectories
	fakeAgentModes["session-config"] = fakeSessionConfig
}

func expectSessionRequest(w *testWire, method string, match func(map[string]json.RawMessage) bool) (testMessage, error) {
	msg, err := w.receive()
	if err != nil {
		return testMessage{}, err
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(msg.Params, &params); err != nil {
		return testMessage{}, err
	}
	if msg.Method != method || len(msg.ID) == 0 || !match(params) {
		return testMessage{}, fmt.Errorf("expected request %s, got %s %s", method, msg.Method, msg.Params)
	}
	return msg, nil
}

func newSessionParams(params map[string]json.RawMessage, wantAdditional bool) bool {
	var cwd string
	if json.Unmarshal(params["cwd"], &cwd) != nil || !filepath.IsAbs(cwd) || string(params["mcpServers"]) != "[]" {
		return false
	}
	additional, present := params["additionalDirectories"]
	if !wantAdditional {
		return !present
	}
	var paths []string
	return json.Unmarshal(additional, &paths) == nil && len(paths) == 1 && paths[0] == filepath.Join(cwd, "extra")
}

func fakeSessionProtocol(w *testWire) error {
	msg, err := expectSessionRequest(w, "session/new", func(p map[string]json.RawMessage) bool { return newSessionParams(p, true) })
	if err != nil {
		return err
	}
	if err := w.send(testMessage{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(`{
		"sessionId":"live",
		"configOptions":` + sessionConfigOptions + `,
		"modes":{"currentModeId":"build","availableModes":[{"id":"build","name":"Build","description":"Make changes"}]},
		"models":{"currentModelId":"small","availableModels":[{"modelId":"small","name":"Small","description":"Fast"}]},
		"futureField":{"flag":true}
	}`)}); err != nil {
		return err
	}
	msg, err = expectSessionRequest(w, "session/load", func(p map[string]json.RawMessage) bool {
		return newSessionParams(p, true) && string(p["sessionId"]) == `"restored"`
	})
	if err != nil {
		return err
	}
	if err := w.send(testMessage{JSONRPC: "2.0", Method: "session/update", Params: json.RawMessage(`{
		"sessionId":"restored","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"historic prompt"}}
	}`)}); err != nil {
		return err
	}
	if err := w.send(testMessage{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(`{"configOptions":` + sessionConfigOptions + `}`)}); err != nil {
		return err
	}
	msg, err = expectSessionRequest(w, "authenticate", func(p map[string]json.RawMessage) bool {
		return string(p["methodId"]) == `"agent-login"`
	})
	if err != nil {
		return err
	}
	return w.send(testMessage{JSONRPC: "2.0", ID: msg.ID, Error: &RPCError{
		Code: -32000, Message: "Authentication required", Data: json.RawMessage(`{"provider":"fixture"}`),
	}})
}

func fakeNewSessionWithoutDirectories(w *testWire) error {
	msg, err := expectSessionRequest(w, "session/new", func(p map[string]json.RawMessage) bool { return newSessionParams(p, false) })
	if err != nil {
		return err
	}
	return w.send(testMessage{JSONRPC: "2.0", ID: msg.ID, Result: json.RawMessage(`{"sessionId":"live"}`)})
}

func fakeSessionConfig(w *testWire) error {
	for _, want := range []struct{ method, config, value, kind, legacyID, legacyValue string }{
		{method: "session/set_config_option", config: `"model"`, value: `"small"`},
		{method: "session/set_config_option", config: `"memory"`, value: "false", kind: `"boolean"`},
		{method: "session/set_mode", legacyID: "modeId", legacyValue: `"build"`},
		{method: "session/set_model", legacyID: "modelId", legacyValue: `"small"`},
	} {
		msg, err := expectSessionRequest(w, want.method, func(p map[string]json.RawMessage) bool {
			return string(p["sessionId"]) == `"live"` &&
				string(p["configId"]) == want.config && string(p["value"]) == want.value &&
				string(p["type"]) == want.kind && string(p[want.legacyID]) == want.legacyValue
		})
		if err != nil {
			return err
		}
		result := json.RawMessage(`{}`)
		if want.config != "" {
			result = json.RawMessage(`{"configOptions":` + sessionConfigOptions + `}`)
		}
		if err := w.send(testMessage{JSONRPC: "2.0", ID: msg.ID, Result: result}); err != nil {
			return err
		}
	}
	return nil
}

func startSessionFixture(t *testing.T, mode string, client Client) (*Conn, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	conn, err := Start(ctx, fakeSpec(t, mode), ClientInfo{Name: "test", Version: "1"}, client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close agent: %v", err)
		}
	})
	return conn, ctx
}

func TestNewAndLoadSession(t *testing.T) {
	client := &recordingUpdateClient{updates: make(chan SessionNotification, 1)}
	conn, ctx := startSessionFixture(t, "session-protocol", client)
	checkAgentInfo(t, ctx, conn)
	cwd := t.TempDir()
	if _, err := conn.NewSession(ctx, NewSessionRequest{CWD: "relative"}); err == nil {
		t.Fatal("relative working directory was accepted")
	}
	if _, err := conn.NewSession(ctx, NewSessionRequest{CWD: cwd, AdditionalDirectories: []string{"relative"}}); err == nil {
		t.Fatal("relative additional directory was accepted")
	}
	extra := []string{filepath.Join(cwd, "extra")}
	state, err := conn.NewSession(ctx, NewSessionRequest{CWD: cwd, AdditionalDirectories: extra})
	if err != nil {
		t.Fatal(err)
	}
	if state.SessionID != "live" || state.Modes == nil || state.Modes.CurrentModeID != "build" ||
		len(state.Modes.AvailableModes) != 1 || state.Modes.AvailableModes[0] != (Mode{ID: "build", Name: "Build", Description: "Make changes"}) {
		t.Fatalf("unexpected session and modes: %+v, modes %+v", state, state.Modes)
	}
	if state.Models == nil || state.Models.CurrentModelID != "small" || len(state.Models.AvailableModels) != 1 ||
		state.Models.AvailableModels[0] != (Model{ModelID: "small", Name: "Small", Description: "Fast"}) {
		t.Fatalf("unexpected models: %+v", state.Models)
	}
	checkConfigOptions(t, state.ConfigOptions)
	loaded, err := conn.LoadSession(ctx, LoadSessionRequest{SessionID: "restored", CWD: cwd, AdditionalDirectories: extra})
	if err != nil || loaded.SessionID != "restored" || len(loaded.ConfigOptions) != 3 {
		t.Fatalf("LoadSession = %+v, %v", loaded, err)
	}
	replayed := nextUpdate(t, client)
	chunk, ok := replayed.Update.(UpdateMessageChunk)
	if replayed.SessionID != "restored" || !ok || chunk.Role != "user" || chunk.Content.Text != "historic prompt" {
		t.Fatalf("unexpected replay: %+v", replayed)
	}
	err = conn.Authenticate(ctx, "agent-login")
	var rpcError *RPCError
	if !IsAuthRequired(fmt.Errorf("authenticate: %w", err)) || !errors.As(err, &rpcError) ||
		rpcError.Message != "Authentication required" || string(rpcError.Data) != `{"provider":"fixture"}` {
		t.Fatalf("Authenticate error = %v", err)
	}
}

func checkAgentInfo(t *testing.T, ctx context.Context, conn *Conn) {
	t.Helper()
	info := conn.Agent()
	caps := info.AgentCapabilities
	if info.ProtocolVersion != 1 || info.AgentInfo == nil || info.AgentInfo.Title != "Test Agent" ||
		!caps.LoadSession || !caps.PromptCapabilities.Image || !caps.PromptCapabilities.EmbeddedContext ||
		!caps.McpCapabilities.HTTP || !caps.McpCapabilities.SSE || caps.SessionCapabilities.AdditionalDirectories == nil {
		t.Fatalf("unexpected initialize response: %+v", info)
	}
	if len(info.AuthMethods) != 2 || info.AuthMethods[0].Type != "terminal" || info.AuthMethods[1].Type != "agent" ||
		len(info.AuthMethods[0].Args) != 1 || info.AuthMethods[0].Args[0] != "--login" || info.AuthMethods[0].Env["AUTH"] != "interactive" {
		t.Fatalf("unexpected auth methods: %+v", info.AuthMethods)
	}
	info.AgentInfo.Title = "changed"
	info.AuthMethods[0].Args[0] = "changed"
	info.AuthMethods[0].Env["AUTH"] = "changed"
	info.AuthMethods[0].Type = "agent"
	if caps.SessionCapabilities.SystemPrompt == nil || caps.SessionCapabilities.SystemPrompt.Mode == nil ||
		caps.SessionCapabilities.SystemPrompt.Mode.Override == nil {
		t.Fatalf("unexpected system prompt capabilities: %+v", caps.SessionCapabilities.SystemPrompt)
	}
	info.AgentCapabilities.SessionCapabilities.SystemPrompt.Mode.Override = nil
	fresh := conn.Agent()
	if fresh.AgentInfo.Title != "Test Agent" || fresh.AuthMethods[0].Args[0] != "--login" || fresh.AuthMethods[0].Env["AUTH"] != "interactive" ||
		fresh.AgentCapabilities.SessionCapabilities.SystemPrompt.Mode.Override == nil {
		t.Fatal("Agent returned connection-owned mutable data")
	}
	if err := conn.Authenticate(ctx, "terminal-login"); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("Authenticate terminal login = %v", err)
	}
}

func checkConfigOptions(t *testing.T, opts []ConfigOption) {
	t.Helper()
	if len(opts) != 3 {
		t.Fatalf("incomplete config list: %+v", opts)
	}
	model, ok := FindOption(opts, "model")
	if !ok || model.ID != "model" || model.CurrentValue != "small" || len(model.Options) != 0 || len(model.Groups) != 2 {
		t.Fatalf("unexpected grouped option: %+v", model)
	}
	values := model.Values()
	if len(values) != 2 || values[0].Value != "small" || values[1] != (ConfigSelectOption{Value: "large", Name: "Large", Description: "Longer context"}) || model.Groups[1].Group != "hosted" {
		t.Fatalf("unexpected flattened values: %+v", values)
	}
	values[0].Name = "changed"
	if model.Groups[0].Options[0].Name != "Small" {
		t.Fatal("Values mutated grouped values")
	}
	mode, ok := FindOption(opts, "mode")
	if !ok || len(mode.Options) != 1 || mode.Options[0].Value != "build" || len(mode.Groups) != 0 {
		t.Fatalf("unexpected flat option: %+v", mode)
	}
	if opts[2].Type != "boolean" || opts[2].CurrentValue != false {
		t.Fatalf("unexpected boolean option: %+v", opts[2])
	}
}

func TestSessionCapabilitiesGate(t *testing.T) {
	for _, mode := range []string{"session-absent-directories", "session-null-directories"} {
		t.Run(mode, func(t *testing.T) {
			conn, ctx := startSessionFixture(t, mode, nil)
			cwd := t.TempDir()
			if _, err := conn.LoadSession(ctx, LoadSessionRequest{CWD: cwd, SessionID: "old"}); !errors.Is(err, ErrNotSupported) {
				t.Fatalf("LoadSession without capability = %v", err)
			}
			if _, err := conn.NewSession(ctx, NewSessionRequest{CWD: cwd, AdditionalDirectories: []string{filepath.Join(cwd, "extra")}}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSetSessionConfig(t *testing.T) {
	conn, ctx := startSessionFixture(t, "session-config", nil)
	for _, option := range []struct {
		id    string
		value any
	}{{"model", "small"}, {"memory", false}} {
		opts, err := conn.SetConfigOption(ctx, "live", option.id, option.value)
		if err != nil {
			t.Fatal(err)
		}
		checkConfigOptions(t, opts)
	}
	if err := conn.SetMode(ctx, "live", "build"); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetModel(ctx, "live", "small"); err != nil {
		t.Fatal(err)
	}
}
