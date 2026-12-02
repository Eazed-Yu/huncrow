package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

type callbackClient struct {
	permission func(context.Context, PermissionRequest) (PermissionOutcome, error)
	read       func(context.Context, ReadTextFileRequest) (string, error)
	write      func(context.Context, WriteTextFileRequest) error
}

func (c callbackClient) RequestPermission(ctx context.Context, req PermissionRequest) (PermissionOutcome, error) {
	return c.permission(ctx, req)
}

func (c callbackClient) ReadTextFile(ctx context.Context, req ReadTextFileRequest) (string, error) {
	return c.read(ctx, req)
}

func (c callbackClient) WriteTextFile(ctx context.Context, req WriteTextFileRequest) error {
	return c.write(ctx, req)
}

func (c callbackClient) SessionUpdate(SessionNotification) {}

func init() {
	fakeAgentModes["callbacks-permission"] = fakePermissionRounds
	fakeAgentModes["callbacks-context"] = fakePermissionContext
	fakeAgentModes["callbacks-filesystem"] = fakeFilesystemCallbacks
}

func TestPermissionCallbacks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	entered := make(chan struct{})
	client := callbackClient{permission: func(ctx context.Context, req PermissionRequest) (PermissionOutcome, error) {
		if req.SessionID != "session" || len(req.Options) != 1 || req.Options[0].Kind != "allow_once" {
			return PermissionOutcome{}, fmt.Errorf("unexpected permission request %+v", req)
		}
		switch req.ToolCall.ToolCallID {
		case "choose":
			return PermissionOutcome{OptionID: req.Options[0].OptionID}, nil
		case "wait":
			close(entered)
			<-ctx.Done()
			// A simultaneous UI decision must not override the cancelled context.
			return PermissionOutcome{OptionID: req.Options[0].OptionID}, nil
		default:
			t.Errorf("cancelled prompt called client for %q", req.ToolCall.ToolCallID)
			return PermissionOutcome{OptionID: req.Options[0].OptionID}, nil
		}
	}}
	conn := startCallbackAgent(t, ctx, fakeSpec(t, "callbacks-permission"), client)
	checkPrompt(t, ctx, conn, StopEndTurn)
	finished := make(chan error, 1)
	go func() {
		reason, err := conn.Prompt(ctx, "session", nil)
		if err == nil && reason != StopCancelled {
			err = fmt.Errorf("stop reason %q, want %q", reason, StopCancelled)
		}
		finished <- err
	}()
	awaitPermission(t, ctx, entered)
	if err := conn.SetMode(ctx, "session", "plan"); err != nil {
		t.Fatalf("SetMode while permission is pending: %v", err)
	}
	if err := conn.Cancel("session"); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	checkPrompt(t, ctx, conn, StopEndTurn)
}

func TestPermissionPromptContextCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	entered := make(chan struct{})
	client := callbackClient{permission: func(ctx context.Context, _ PermissionRequest) (PermissionOutcome, error) {
		close(entered)
		<-ctx.Done()
		return PermissionOutcome{}, ctx.Err()
	}}
	conn := startCallbackAgent(t, ctx, fakeSpec(t, "callbacks-context"), client)
	promptCtx, cancelPrompt := context.WithCancel(ctx)
	defer cancelPrompt()
	finished := make(chan error, 1)
	go func() {
		_, err := conn.Prompt(promptCtx, "session", nil)
		finished <- err
	}()
	awaitPermission(t, ctx, entered)
	cancelPrompt()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatalf("Prompt returned %v, want context.Canceled", err)
	}
	// The fake agent answers this RPC only after observing the cancelled reply.
	if err := conn.SetMode(ctx, "session", "plan"); err != nil {
		t.Fatalf("agent did not acknowledge cancelled permission: %v", err)
	}
}

func startCallbackAgent(t *testing.T, ctx context.Context, spec LaunchSpec, client Client, opts ...Option) *Conn {
	t.Helper()
	conn, err := Start(ctx, spec, ClientInfo{Name: "fake-client"}, client, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	return conn
}

func checkPrompt(t *testing.T, ctx context.Context, conn *Conn, want StopReason) {
	t.Helper()
	if reason, err := conn.Prompt(ctx, "session", nil); err != nil || reason != want {
		t.Fatalf("Prompt returned (%q, %v), want (%q, nil)", reason, err, want)
	}
}

func awaitPermission(t *testing.T, ctx context.Context, entered <-chan struct{}) {
	t.Helper()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("permission callback did not start")
	}
}

func fakePermissionRounds(w *testWire) error {
	if err := fakePermissionSelection(w); err != nil {
		return err
	}
	prompt, err := expectCallbackMethod(w, "session/prompt")
	if err != nil {
		return err
	}
	if err := sendFakePermission(w, "wait"); err != nil {
		return err
	}
	if err := fakeCallbackModeReply(w); err != nil {
		return err
	}
	if err := fakeCancelReplies(w, true); err != nil {
		return err
	}
	if err := sendFakePermission(w, "late"); err != nil {
		return err
	}
	late, err := w.receive()
	if err != nil {
		return err
	}
	if err := checkFakePermissionReply(late, "late", "cancelled", ""); err != nil {
		return err
	}
	if err := w.send(testMessage{ID: prompt.ID, Result: testJSON(map[string]string{"stopReason": "cancelled"})}); err != nil {
		return err
	}
	return fakePermissionSelection(w)
}

func fakePermissionSelection(w *testWire) error {
	prompt, err := expectCallbackMethod(w, "session/prompt")
	if err != nil {
		return err
	}
	if err := sendFakePermission(w, "choose"); err != nil {
		return err
	}
	selected, err := w.receive()
	if err != nil {
		return err
	}
	if err := checkFakePermissionReply(selected, "choose", "selected", "allow"); err != nil {
		return err
	}
	return w.send(testMessage{ID: prompt.ID, Result: testJSON(map[string]string{"stopReason": "end_turn"})})
}

func fakePermissionContext(w *testWire) error {
	if _, err := expectCallbackMethod(w, "session/prompt"); err != nil {
		return err
	}
	if err := sendFakePermission(w, "wait"); err != nil {
		return err
	}
	return fakeCancelReplies(w, false)
}

func fakeCancelReplies(w *testWire, notify bool) error {
	seenCancelled, seenOther := false, false
	var modeID json.RawMessage
	for range 2 {
		msg, err := w.receive()
		if err != nil {
			return err
		}
		switch {
		case msg.Method == "session/cancel" && notify:
			if string(msg.Params) != `{"sessionId":"session"}` || len(msg.ID) != 0 {
				return fmt.Errorf("invalid cancel notification %+v", msg)
			}
			seenOther = true
		case msg.Method == "session/set_mode" && !notify:
			seenOther = true
			modeID = msg.ID
		default:
			if err := checkFakePermissionReply(msg, "wait", "cancelled", ""); err != nil {
				return err
			}
			seenCancelled = true
		}
	}
	if !seenCancelled || !seenOther {
		return fmt.Errorf("expected cancelled permission and confirmation RPC")
	}
	if modeID != nil {
		return w.send(testMessage{ID: modeID, Result: testJSON(struct{}{})})
	}
	return nil
}

func sendFakePermission(w *testWire, id string) error {
	return w.send(testMessage{ID: testJSON(id), Method: "session/request_permission", Params: testJSON(map[string]any{
		"sessionId": "session", "toolCall": map[string]string{"toolCallId": id},
		"options": []map[string]string{{"optionId": "allow", "name": "Allow once", "kind": "allow_once"}},
	})})
}

func checkFakePermissionReply(msg testMessage, id, outcome, optionID string) error {
	want := []byte(`{"outcome":{"outcome":"cancelled"}}`)
	if outcome == "selected" {
		want = []byte(`{"outcome":{"outcome":"selected","optionId":"` + optionID + `"}}`)
	}
	if msg.Error != nil || !slices.Equal(msg.ID, testJSON(id)) || !slices.Equal(msg.Result, want) {
		return fmt.Errorf("permission %q reply got id=%s result=%s error=%v, want %s", id, msg.ID, msg.Result, msg.Error, want)
	}
	return nil
}

func fakeCallbackModeReply(w *testWire) error {
	mode, err := expectCallbackMethod(w, "session/set_mode")
	if err != nil {
		return err
	}
	return w.send(testMessage{ID: mode.ID, Result: testJSON(struct{}{})})
}

func expectCallbackMethod(w *testWire, method string) (testMessage, error) {
	msg, err := w.receive()
	if err == nil && msg.Method != method {
		err = fmt.Errorf("got message method %q, want %q", msg.Method, method)
	}
	return msg, err
}
