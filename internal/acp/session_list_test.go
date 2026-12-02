package acp

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func init() {
	fakeAgentInitialize["session-list"] = json.RawMessage(`{
		"protocolVersion":1,"agentCapabilities":{"sessionCapabilities":{"list":{}}}
	}`)
	fakeAgentModes["session-list"] = fakeListSessions
}

func fakeListSessions(w *testWire) error {
	var cwd string
	msg, err := expectSessionRequest(w, "session/list", func(p map[string]json.RawMessage) bool {
		return len(p) == 1 && json.Unmarshal(p["cwd"], &cwd) == nil && filepath.IsAbs(cwd)
	})
	if err != nil {
		return err
	}
	page := map[string]any{
		"sessions": []map[string]string{{
			"sessionId": "live", "cwd": cwd, "title": "Session", "updatedAt": "2026-12-02T12:00:00Z",
		}},
		"nextCursor": "page+2=",
	}
	if err := w.send(testMessage{ID: msg.ID, Result: testJSON(page)}); err != nil {
		return err
	}
	msg, err = expectSessionRequest(w, "session/list", func(p map[string]json.RawMessage) bool {
		return len(p) == 2 && string(p["cwd"]) == string(testJSON(cwd)) && string(p["cursor"]) == `"page+2="`
	})
	if err != nil {
		return err
	}
	page["sessions"] = []map[string]any{{"sessionId": "older", "cwd": cwd, "title": nil}}
	page["nextCursor"] = nil
	if err := w.send(testMessage{ID: msg.ID, Result: testJSON(page)}); err != nil {
		return err
	}
	for _, result := range []json.RawMessage{json.RawMessage(`{"sessions":[]}`), json.RawMessage(`{}`)} {
		msg, err := expectSessionRequest(w, "session/list", func(p map[string]json.RawMessage) bool { return len(p) == 0 })
		if err != nil {
			return err
		}
		if err := w.send(testMessage{ID: msg.ID, Result: result}); err != nil {
			return err
		}
	}
	return nil
}

func TestListSessions(t *testing.T) {
	conn, ctx := startSessionFixture(t, "session-list", nil)
	if _, err := conn.ListSessions(ctx, ListSessionsRequest{CWD: "relative"}); err == nil {
		t.Fatal("relative working directory was accepted")
	}
	cwd := t.TempDir()
	page, err := conn.ListSessions(ctx, ListSessionsRequest{CWD: cwd})
	title, updatedAt := "Session", "2026-12-02T12:00:00Z"
	want := []SessionSummary{{SessionID: "live", CWD: cwd, Title: &title, UpdatedAt: &updatedAt}}
	if err != nil || page.NextCursor != "page+2=" || !reflect.DeepEqual(page.Sessions, want) {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	page, err = conn.ListSessions(ctx, ListSessionsRequest{CWD: cwd, Cursor: page.NextCursor})
	want = []SessionSummary{{SessionID: "older", CWD: cwd}}
	if err != nil || page.NextCursor != "" || !reflect.DeepEqual(page.Sessions, want) {
		t.Fatalf("last page = %+v, %v", page, err)
	}
	page, err = conn.ListSessions(ctx, ListSessionsRequest{})
	if err != nil || page.Sessions == nil || len(page.Sessions) != 0 || page.NextCursor != "" {
		t.Fatalf("empty page = %+v, %v", page, err)
	}
	if _, err := conn.ListSessions(ctx, ListSessionsRequest{}); err == nil {
		t.Fatal("accepted session list response without a sessions array")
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
			if _, err := conn.ListSessions(ctx, ListSessionsRequest{CWD: cwd}); !errors.Is(err, ErrNotSupported) {
				t.Fatalf("ListSessions without capability = %v", err)
			}
			if _, err := conn.NewSession(ctx, NewSessionRequest{CWD: cwd, AdditionalDirectories: []string{filepath.Join(cwd, "extra")}}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
