package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/acp"
)

const serviceFakeScenarioEnv = "HUNCROW_SERVICE_TEST_SCENARIO"

var serviceFakeScenarios = map[string]func(*serviceFakeWire) error{}

func TestMain(m *testing.M) {
	scenario := os.Getenv(serviceFakeScenarioEnv)
	if scenario == "" {
		os.Exit(m.Run())
	}
	run := serviceFakeScenarios[scenario]
	if run == nil {
		fmt.Fprintf(os.Stderr, "unknown fake ACP scenario %q\n", scenario)
		os.Exit(1)
	}
	if err := run(&serviceFakeWire{decoder: json.NewDecoder(os.Stdin), encoder: json.NewEncoder(os.Stdout)}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

type serviceFakeMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acp.RPCError   `json:"error,omitempty"`
}

type serviceFakeWire struct {
	decoder *json.Decoder
	encoder *json.Encoder
}

func (w *serviceFakeWire) read() (serviceFakeMessage, error) {
	var msg serviceFakeMessage
	if err := w.decoder.Decode(&msg); err != nil {
		return msg, err
	}
	if msg.JSONRPC != "2.0" {
		return msg, fmt.Errorf("unexpected JSON-RPC version %q", msg.JSONRPC)
	}
	return msg, nil
}

func (w *serviceFakeWire) write(msg serviceFakeMessage) error {
	msg.JSONRPC = "2.0"
	return w.encoder.Encode(msg)
}

func (w *serviceFakeWire) request(method string, params any) (json.RawMessage, error) {
	msg, err := w.read()
	if err != nil {
		return nil, err
	}
	if msg.Method != method || msg.ID == nil {
		return nil, fmt.Errorf("expected %s request, got method %q with id %s", method, msg.Method, msg.ID)
	}
	if params != nil {
		if err := json.Unmarshal(msg.Params, params); err != nil {
			return nil, fmt.Errorf("decode %s params: %w", method, err)
		}
	}
	return msg.ID, nil
}

func (w *serviceFakeWire) initialize(extra map[string]any) error {
	var params struct {
		ProtocolVersion int            `json:"protocolVersion"`
		Client          acp.ClientInfo `json:"clientInfo"`
	}
	id, err := w.request("initialize", &params)
	if err != nil {
		return err
	}
	if params.ProtocolVersion != 1 || params.Client.Name == "" {
		return fmt.Errorf("unexpected initialize params: %+v", params)
	}
	result := map[string]any{"protocolVersion": 1}
	for key, value := range extra {
		result[key] = value
	}
	return w.reply(id, result)
}

func (w *serviceFakeWire) reply(id json.RawMessage, result any) error {
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return w.write(serviceFakeMessage{ID: id, Result: body})
}

func (w *serviceFakeWire) replyError(id json.RawMessage, rpcErr acp.RPCError) error {
	return w.write(serviceFakeMessage{ID: id, Error: &rpcErr})
}

func (w *serviceFakeWire) notify(method string, params any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return w.write(serviceFakeMessage{Method: method, Params: body})
}

func (w *serviceFakeWire) update(sessionID string, update any) error {
	return w.notify("session/update", map[string]any{"sessionId": sessionID, "update": update})
}

func (w *serviceFakeWire) sendRequest(id int, method string, params any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return w.write(serviceFakeMessage{ID: json.RawMessage(strconv.Itoa(id)), Method: method, Params: body})
}

func (w *serviceFakeWire) call(id int, method string, params, result any) error {
	if err := w.sendRequest(id, method, params); err != nil {
		return err
	}
	msg, err := w.read()
	if err != nil {
		return err
	}
	if msg.Method != "" || string(msg.ID) != strconv.Itoa(id) || (msg.Error == nil) == (msg.Result == nil) {
		return fmt.Errorf("received invalid response for %s id %d: %+v", method, id, msg)
	}
	if msg.Error != nil {
		return msg.Error
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(msg.Result, result)
}

func (w *serviceFakeWire) expectClose() error {
	msg, err := w.read()
	if err == io.EOF {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("expected the client to close, got method %q with id %s", msg.Method, msg.ID)
}

func serviceFakeAgent(t testing.TB, scenario string) Agent {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return Agent{ID: scenario, Name: "Fake ACP agent", Status: Ready, Launch: LaunchCommand{
		Command: executable,
		Env:     []string{serviceFakeScenarioEnv + "=" + scenario, "GORACE=atexit_sleep_ms=0"},
	}}
}

const serviceTestTimeout = 5 * time.Second

func newServiceTestContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), serviceTestTimeout)
	t.Cleanup(cancel)
	return ctx
}

func newTestService(t *testing.T, host Host) *Service {
	t.Helper()
	// Cleanups run last-in first-out. Creating the test's temporary directory
	// first registers its removal before Shutdown, so agents whose working
	// directory is inside it have exited before Windows tries to delete it.
	t.TempDir()
	s := NewService(ServiceOptions{Client: acp.ClientInfo{Name: "test", Version: "1"}, Host: host})
	t.Cleanup(s.Shutdown)
	return s
}

type serviceTestHost struct {
	t      *testing.T
	events chan Event
}

func newServiceTestHost(t *testing.T) *serviceTestHost {
	t.Helper()
	return &serviceTestHost{t: t, events: make(chan Event, 128)}
}

func (*serviceTestHost) OpenDocument(string) (string, bool) { return "", false }

func (*serviceTestHost) ApplyToOpenDocument(string, string) (bool, error) { return false, nil }

func (h *serviceTestHost) Event(event Event) {
	select {
	case h.events <- event:
	default:
		h.t.Errorf("service event buffer exhausted at %T", event)
	}
}

func (h *serviceTestHost) next(t *testing.T) Event {
	t.Helper()
	select {
	case event := <-h.events:
		return event
	case <-time.After(serviceTestTimeout):
		t.Fatal("waiting for a service event")
		return nil
	}
}
