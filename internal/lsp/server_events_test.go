package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func fakeNotice(method, params string) rpcMessage {
	return rpcMessage{Version: "2.0", Method: method, Params: json.RawMessage(params)}
}

func startEventServer(t *testing.T, config fakeConfig) (*Manager, string, string) {
	t.Helper()
	root := t.TempDir()
	m, transcript := fakeManager(t, root, config)
	path := filepath.Join(root, "main.go")
	m.Open(path, "go", 1, "a")
	managerReady(t, m)
	return m, path, transcript
}

func queryEventServer(t *testing.T, m *Manager, path string) {
	t.Helper()
	ctx, cancel := eventServerContext(t)
	defer cancel()
	// The fake server sends the batch before the hover response. Returning
	// from Hover means the RPC reader has processed that entire batch.
	if _, err := m.Hover(ctx, path, 0); err != nil {
		t.Fatal(err)
	}
}

func eventServerContext(t *testing.T) (context.Context, context.CancelFunc) {
	return context.WithTimeout(t.Context(), 5*time.Second)
}

func syncServerCallbacks(t *testing.T, m *Manager) {
	t.Helper()
	done := make(chan struct{})
	m.mu.Lock()
	m.enqueueEvent(func() { close(done) })
	m.mu.Unlock()
	receiveServerEvent(t, done)
}

func receiveServerEvent[T any](t *testing.T, events <-chan T) T {
	t.Helper()
	select {
	case event := <-events:
		return event
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server event")
		var zero T
		return zero
	}
}

func TestLSPServerMessages(t *testing.T) {
	failed := fakeNotice("window/showMessage", `{"type":1,"message":"build failed"}`)
	request := fakeNotice("window/showMessageRequest", `{"type":2,"message":"restart suggested","actions":[{"title":"Restart"}]}`)
	request.ID = json.RawMessage(`"show-1"`)
	longMessage := strings.Repeat("界", 220)
	visibleMessage := strings.Repeat("界", 200)
	m, path, transcript := startEventServer(t, fakeConfig{QueryEvents: [][]rpcMessage{
		{
			failed,
			fakeNotice("window/showMessage", `{"type":2,"message":"check configuration"}`),
			fakeNotice("window/showMessage", `{"type":3,"message":"index ready"}`),
			fakeNotice("window/logMessage", `{"type":1,"message":"logged error"}`),
			fakeNotice("window/showMessage", `{"type":2,"message":"build failed"}`),
			request,
			fakeNotice("window/showMessage", fmt.Sprintf(`{"type":1,"message":%q}`, longMessage)),
		},
		{failed},
		{failed},
	}})
	var log lockedLog
	m.SetLog(&log)
	messages := captureServerMessages(m)
	queryEventServer(t, m, path)
	assertServerMessages(t, m, messages,
		ServerMessage{Server: "fake", Type: MessageError, Message: "build failed"},
		ServerMessage{Server: "fake", Type: MessageWarning, Message: "check configuration"},
		ServerMessage{Server: "fake", Type: MessageWarning, Message: "restart suggested"},
		ServerMessage{Server: "fake", Type: MessageError, Message: visibleMessage},
	)
	checkShowMessageReply(t, transcript, request.ID)
	ageServerMessages(m, 8*time.Second)
	queryEventServer(t, m, path)
	assertServerMessages(t, m, messages)
	ageServerMessages(m, 11*time.Second)
	queryEventServer(t, m, path)
	assertServerMessages(t, m, messages, ServerMessage{Server: "fake", Type: MessageError, Message: "build failed"})
	checkServerMessageLogs(t, log.String())
	if output := log.String(); !strings.Contains(output, visibleMessage) || strings.Contains(output, visibleMessage+"界") {
		t.Error("log output did not truncate the long server message to 200 characters")
	}
}

func checkShowMessageReply(t *testing.T, transcript string, id json.RawMessage) {
	t.Helper()
	var responses []fakeEvent
	waitFor(t, 5*time.Second, "showMessageRequest reply", func() bool {
		responses = matchingEvents(t, transcript, fakeServerResponse)
		return len(responses) != 0
	})
	reply := decodeParams[rpcMessage](t, responses[0])
	if reply.Version != "2.0" || string(reply.ID) != string(id) || reply.Error != nil || string(reply.Result) != "null" {
		t.Fatalf("showMessageRequest reply = %s, want JSON-RPC success with null result", responses[0].Params)
	}
}

func ageServerMessages(m *Manager, age time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range m.servers[0].recentMessages {
		m.servers[0].recentMessages[key] = time.Now().Add(-age)
	}
}

func checkServerMessageLogs(t *testing.T, log string) {
	t.Helper()
	for _, message := range []string{"build failed", "check configuration", "index ready", "logged error", "restart suggested"} {
		count := 0
		for line := range strings.SplitSeq(log, "\n") {
			if strings.Contains(line, "fake") && strings.Contains(line, message) {
				count++
			}
		}
		want := 1
		if message == "build failed" {
			want = 4
		}
		if count != want {
			t.Errorf("%q logged with the server name %d times, want %d in %q", message, count, want, log)
		}
	}
}

func captureServerMessages(m *Manager) <-chan ServerMessage {
	messages := make(chan ServerMessage, 16)
	m.OnMessage(func(message ServerMessage) {
		_ = m.Status()
		messages <- message
	})
	return messages
}

func assertServerMessages(t *testing.T, m *Manager, messages <-chan ServerMessage, want ...ServerMessage) {
	t.Helper()
	syncServerCallbacks(t, m)
	var got []ServerMessage
	for len(messages) != 0 {
		got = append(got, <-messages)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("server messages = %+v, want %+v", got, want)
	}
}

func TestLSPLanguageStatus(t *testing.T) {
	starting := fakeNotice("language/status", `{"type":"Starting","message":"Importing projects"}`)
	m, path, _ := startEventServer(t, fakeConfig{QueryEvents: [][]rpcMessage{
		{starting},
		{fakeNotice("language/status", `{"type":"Started","message":"Ready"}`)},
		{starting},
		{fakeNotice("language/status", `{"type":"ServiceReady","message":"Ready"}`)},
		{starting},
		{fakeNotice("language/status", `{"type":"Error","message":"Maven import failed"}`)},
		{
			fakeNotice("language/status", `{"type":"ProjectStatus","message":"OK"}`),
			fakeNotice("language/status", `{"type":"Unrecognized","message":"ignored"}`),
			fakeNotice("language/status", `{"type":"ProjectStatus","message":"WARNING"}`),
			fakeNotice("language/status", `{"type":"ProjectStatus","message":"ERROR"}`),
		},
	}})
	messages := captureServerMessages(m)
	for range 3 {
		queryEventServer(t, m, path)
		assertProgressSnapshot(t, m, []Progress{{Title: "Importing projects", Percentage: -1}})
		queryEventServer(t, m, path)
		assertProgressSnapshot(t, m, nil)
	}
	assertServerMessages(t, m, messages, ServerMessage{Server: "fake", Type: MessageError, Message: "Maven import failed"})
	queryEventServer(t, m, path)
	assertProgressSnapshot(t, m, nil)
	assertServerMessages(t, m, messages,
		ServerMessage{Server: "fake", Type: MessageWarning, Message: "WARNING"},
		ServerMessage{Server: "fake", Type: MessageWarning, Message: "ERROR"},
	)
}

func TestLSPLanguageStatusDuringInitialize(t *testing.T) {
	root := t.TempDir()
	gate := filepath.Join(root, "initialize")
	m, _ := fakeManager(t, root, fakeConfig{
		Gate: gate,
		InitializeEvents: []rpcMessage{
			fakeNotice("language/status", `{"type":"Starting","message":"Importing projects"}`),
		},
	})
	m.Open(filepath.Join(root, "main.go"), "go", 1, "a")
	want := []Progress{{Title: "Importing projects", Percentage: -1}}
	waitFor(t, 5*time.Second, "progress before initialize completes", func() bool {
		status := m.Status()[0]
		return status.State == Starting && slices.Equal(status.Progress, want)
	})
	testFile(t, gate)
	managerReady(t, m)
	assertProgressSnapshot(t, m, want)
}
