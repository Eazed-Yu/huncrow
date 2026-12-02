package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/acp"
)

func init() {
	serviceFakeScenarios["option-routing"] = fakeServiceOptions
	serviceFakeScenarios["auth-required"] = fakeServiceAuthentication
}

func TestServiceOptionRouting(t *testing.T) {
	agent, ws := serviceFakeAgent(t, "option-routing"), Workspace{Root: t.TempDir()}
	host := newServiceTestHost(t)
	svc, ctx := newTestService(t, host), newServiceTestContext(t)
	legacy, err := svc.Open(ctx, agent, ws)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceOptions(t, legacy.Options, syntheticModeID, "build", syntheticModelID, "small")
	if legacy.Options[0].Category != "mode" || legacy.Options[1].Category != "model" ||
		legacy.Options[0].Type != "select" || legacy.Options[1].Type != "select" ||
		len(legacy.Options[0].Values()) != 2 || len(legacy.Options[1].Values()) != 2 {
		t.Fatalf("unexpected legacy options: %#v", legacy.Options)
	}
	legacy.Options[0].Options[0].Value = "mutated snapshot"
	options, err := svc.SetOption(ctx, legacy.ID, syntheticModeID, "plan")
	if err != nil {
		t.Fatal(err)
	}
	assertServiceOptions(t, options, syntheticModeID, "plan", syntheticModelID, "small")
	if options[0].Options[0].Value != "build" {
		t.Fatalf("caller mutated service options: %#v", options)
	}
	options, err = svc.SetOption(ctx, legacy.ID, syntheticModelID, "large")
	if err != nil {
		t.Fatal(err)
	}
	assertServiceOptions(t, options, syntheticModeID, "build", syntheticModelID, "large")
	if evt := host.next(t); evt != (EventUpdate{Chat: legacy.ID, Update: acp.UpdateCurrentMode{ModeID: "build"}}) {
		t.Fatalf("legacy mode update event = %#v", evt)
	}
	native, err := svc.Open(ctx, agent, ws)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceOptions(t, native.Options, "permission", "ask")
	options, err = svc.SetOption(ctx, native.ID, "permission", "review")
	if err != nil {
		t.Fatal(err)
	}
	assertServiceOptions(t, options, "permission", "review", "effort", "normal")
	empty, err := svc.Open(ctx, agent, ws)
	if err != nil || len(empty.Options) != 0 {
		t.Fatalf("empty native options = %#v, %v", empty.Options, err)
	}
}

func assertServiceOptions(t *testing.T, options []acp.ConfigOption, idAndValues ...string) {
	t.Helper()
	if len(options)*2 != len(idAndValues) {
		t.Fatalf("options = %#v, want id/value pairs %q", options, idAndValues)
	}
	for i, option := range options {
		if option.ID != idAndValues[2*i] || option.CurrentValue != idAndValues[2*i+1] {
			t.Fatalf("options = %#v, want id/value pairs %q", options, idAndValues)
		}
	}
}

func fakeServiceOptions(w *serviceFakeWire) error {
	if err := w.initialize(nil); err != nil {
		return err
	}
	state := map[string]any{
		"sessionId": "legacy",
		"modes":     json.RawMessage(`{"currentModeId":"build","availableModes":[{"id":"build","name":"Build"},{"id":"plan","name":"Plan"}]}`),
		"models":    json.RawMessage(`{"currentModelId":"small","availableModels":[{"modelId":"small","name":"Small"},{"modelId":"large","name":"Large"}]}`),
	}
	if err := fakeServiceOpenWithState(w, state); err != nil {
		return err
	}
	id, err := fakeServiceOptionRequest(w, "session/set_mode", map[string]string{"sessionId": "legacy", "modeId": "plan"})
	if err != nil {
		return err
	}
	if err := w.reply(id, struct{}{}); err != nil {
		return err
	}
	id, err = fakeServiceOptionRequest(w, "session/set_model", map[string]string{"sessionId": "legacy", "modelId": "large"})
	if err != nil {
		return err
	}
	if err := w.update("legacy", map[string]string{"sessionUpdate": "current_mode_update", "currentModeId": "build"}); err != nil {
		return err
	}
	if err := w.reply(id, struct{}{}); err != nil {
		return err
	}
	state["sessionId"] = "native"
	state["configOptions"] = json.RawMessage(`[{"id":"permission","name":"Permission","category":"mode","type":"select","currentValue":"ask","options":[{"value":"ask","name":"Ask"},{"value":"review","name":"Review"}]}]`)
	if err := fakeServiceOpenWithState(w, state); err != nil {
		return err
	}
	id, err = fakeServiceOptionRequest(w, "session/set_config_option", map[string]string{"sessionId": "native", "configId": "permission", "value": "review"})
	if err != nil {
		return err
	}
	if err := w.reply(id, json.RawMessage(`{"configOptions":[{"id":"permission","category":"mode","type":"select","currentValue":"review"},{"id":"effort","category":"thought_level","type":"select","currentValue":"normal"}]}`)); err != nil {
		return err
	}
	state["sessionId"], state["configOptions"] = "empty", json.RawMessage(`[]`)
	if err := fakeServiceOpenWithState(w, state); err != nil {
		return err
	}
	return w.expectClose()
}

func fakeServiceOptionRequest(w *serviceFakeWire, method string, want map[string]string) (json.RawMessage, error) {
	var params map[string]string
	id, err := w.request(method, &params)
	if err != nil {
		return nil, err
	}
	for key, value := range want {
		if params[key] != value {
			return nil, fmt.Errorf("%s params = %v, want %v", method, params, want)
		}
	}
	return id, nil
}

func fakeServiceOpenWithState(w *serviceFakeWire, state map[string]any) error {
	id, err := w.request("session/new", nil)
	if err != nil {
		return err
	}
	return w.reply(id, state)
}

func TestServiceAuthentication(t *testing.T) {
	agent, ws := serviceFakeAgent(t, "auth-required"), Workspace{Root: t.TempDir()}
	svc, ctx := newTestService(t, newServiceTestHost(t)), newServiceTestContext(t)
	_, err := svc.Open(ctx, agent, ws)
	assertServiceAuthError(t, agent.ID, err)
	_, err = svc.Resume(ctx, agent, ws, "previous")
	assertServiceAuthError(t, agent.ID, err)
	if err := svc.Authenticate(ctx, agent, ws, "terminal-login"); !errors.Is(err, acp.ErrNotSupported) {
		t.Fatalf("terminal authentication RPC error = %v", err)
	}
	if err := svc.Authenticate(ctx, agent, ws, "agent-login"); err != nil {
		t.Fatal(err)
	}
	chat, err := svc.Open(ctx, agent, ws)
	if err != nil || chat.SessionID != "authenticated" {
		t.Fatalf("Open after authentication = %#v, %v", chat, err)
	}
}

func assertServiceAuthError(t *testing.T, agentID string, err error) {
	t.Helper()
	var required *AuthRequiredError
	if !errors.As(err, &required) || required.AgentID != agentID || len(required.Methods) != 3 ||
		required.Methods[0].Type != "agent" || required.Methods[1].Type != "terminal" || required.Methods[2].Type != "env_var" {
		t.Fatalf("authentication error = %#v (%v)", required, err)
	}
	method := required.Methods[1]
	if !slices.Equal(method.Args, []string{"login"}) || method.Env["AUTH_SCOPE"] != "test" {
		t.Fatalf("terminal method = %#v", method)
	}
}

func fakeServiceAuthentication(w *serviceFakeWire) error {
	if err := w.initialize(map[string]any{
		"agentCapabilities": map[string]bool{"loadSession": true},
		"authMethods": json.RawMessage(`[{"id":"agent-login","name":"Agent login"},` +
			`{"id":"terminal-login","name":"Terminal login","type":"terminal","args":["login"],"env":{"AUTH_SCOPE":"test"}},` +
			`{"id":"env-login","name":"Environment login","type":"env_var"}]`),
	}); err != nil {
		return err
	}
	for _, method := range []string{"session/new", "session/load"} {
		id, err := w.request(method, nil)
		if err != nil {
			return err
		}
		if err := w.replyError(id, acp.RPCError{Code: -32000, Message: "login required"}); err != nil {
			return err
		}
	}
	id, err := fakeServiceOptionRequest(w, "authenticate", map[string]string{"methodId": "agent-login"})
	if err != nil {
		return err
	}
	if err := w.reply(id, struct{}{}); err != nil {
		return err
	}
	if err := fakeServiceOpenWithState(w, map[string]any{"sessionId": "authenticated"}); err != nil {
		return err
	}
	return w.expectClose()
}

func TestTerminalLogin(t *testing.T) {
	agent := serviceFakeAgent(t, "auth-required")
	agent.Launch.Args = []string{"acp"}
	agent.Launch.Env = []string{"AUTH_SCOPE=base", "OTHER=value"}
	method := acp.AuthMethod{Type: "terminal", Args: []string{"login", "--interactive"}, Env: map[string]string{"AUTH_SCOPE": "test"}}
	launch, ok := TerminalLogin(agent, method)
	if !ok || launch.Command != agent.Launch.Command || !slices.Equal(launch.Args, []string{"acp", "login", "--interactive"}) {
		t.Fatalf("TerminalLogin = %#v, %t", launch, ok)
	}
	env := make(map[string]string)
	for _, entry := range launch.Env {
		key, value, _ := strings.Cut(entry, "=")
		env[key] = value
	}
	if env["OTHER"] != "value" || env["AUTH_SCOPE"] != "test" || agent.Launch.Env[0] != "AUTH_SCOPE=base" {
		t.Fatalf("TerminalLogin env = %v, input env = %v", env, agent.Launch.Env)
	}
	if launch, ok := TerminalLogin(agent, acp.AuthMethod{Type: "agent"}); ok {
		t.Fatalf("agent login unexpectedly yielded a terminal command: %#v", launch)
	}
}
