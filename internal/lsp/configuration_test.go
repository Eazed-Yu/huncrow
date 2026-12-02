package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConfigurationSection(t *testing.T) {
	const settings = `{"python":{"analysis":{"extraPaths":["/lib"]},"enabled":false,"empty":null}}`
	input, err := decodeConfiguration(json.RawMessage(settings))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, section string
		input         map[string]any
		want          string
	}{
		{"whole tree", "", input, settings},
		{"single key", "python", input, `{"analysis":{"extraPaths":["/lib"]},"enabled":false,"empty":null}`},
		{"nested key", "python.analysis.extraPaths", input, `["/lib"]`},
		{"missing key", "python.analysis.missing", input, "null"},
		{"non-object parent", "python.enabled.missing", input, "null"},
		{"array parent", "python.analysis.extraPaths.0", input, "null"},
		{"null parent", "python.empty.missing", input, "null"},
		{"unset tree", "", nil, "null"},
		{"unset section", "python", nil, "null"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := json.Marshal(configurationSection(c.input, c.section))
			if err != nil {
				t.Fatal(err)
			}
			assertConfigurationJSON(t, got, c.want)
		})
	}
}

func TestManagerConfigurationBeforeReady(t *testing.T) {
	root := t.TempDir()
	gate := filepath.Join(root, "initialize")
	m, transcript := fakeManager(t, root, fakeConfig{Gate: gate, ConfigurationItems: json.RawMessage(`[{}]`)})
	path := filepath.Join(root, "file.go")
	m.Open(path, "go", 1, "a")
	waitFor(t, 5*time.Second, "initialize request", func() bool {
		return len(matchingEvents(t, transcript, "initialize")) == 1
	})
	const settings = `{"python":{"defaultInterpreterPath":"/venv/bin/python"}}`
	input := json.RawMessage(settings)
	if err := m.SetConfiguration(input); err != nil {
		t.Fatal(err)
	}
	clear(input)
	testFile(t, gate)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := m.Completion(ctx, path, 0); err != nil {
		t.Fatal(err)
	}
	replies := waitForConfigurationResults(t, transcript, 1)
	assertConfigurationJSON(t, replies[0].Params, "["+settings+"]")
	assertConfigurationNotifications(t, transcript)
}

func TestManagerConfigurationChanges(t *testing.T) {
	root := t.TempDir()
	m, transcript := fakeManager(t, root, fakeConfig{ConfigurationItems: json.RawMessage(`[{},{"section":"python.count"}]`)})
	path := filepath.Join(root, "file.go")
	m.Open(path, "go", 1, "a")
	managerReady(t, m)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	request := func(count int, want string) {
		t.Helper()
		if _, err := m.Completion(ctx, path, 0); err != nil {
			t.Fatal(err)
		}
		replies := waitForConfigurationResults(t, transcript, count)
		assertConfigurationJSON(t, replies[count-1].Params, want)
	}

	const settings = `{"python":{"count":9007199254740993,"enabled":true},"other":true}`
	const equivalent = ` { "other": true, "python": { "enabled": true, "count": 9007199254740993 } } `
	for _, input := range []string{settings, settings, equivalent} {
		if err := m.SetConfiguration(json.RawMessage(input)); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []string{`[]`, `42`, `"python"`, `true`, `null`, `{"python":`, `{} {}`, ""} {
		if err := m.SetConfiguration(json.RawMessage(input)); err == nil {
			t.Errorf("accepted invalid configuration %q", input)
		}
	}
	request(1, "["+settings+",9007199254740993]")
	assertConfigurationNotifications(t, transcript, settings)

	const updated = `{"python":{"count":9007199254740992,"enabled":true},"other":true}`
	if err := m.SetConfiguration(json.RawMessage(updated)); err != nil {
		t.Fatal(err)
	}
	if err := m.SetConfiguration(nil); err != nil {
		t.Fatal(err)
	}
	request(2, "[null,null]")
	if err := m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{settings, `[]`, `{`} {
		if err := m.SetConfiguration(json.RawMessage(input)); err != nil {
			t.Errorf("SetConfiguration(%q) after Shutdown: %v", input, err)
		}
	}
	assertConfigurationNotifications(t, transcript, settings, updated, "null")
}

func TestManagerConcurrentConfiguration(t *testing.T) {
	root := t.TempDir()
	m, transcript := fakeManager(t, root, fakeConfig{ConfigurationItems: json.RawMessage(`[{"section":"left"},{"section":"right"}]`)})
	if err := m.SetConfiguration(json.RawMessage(`{"left":1,"right":1}`)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "file.go")
	m.Open(path, "go", 1, "a")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := m.Completion(ctx, path, 0); err != nil {
		t.Fatal(err)
	}
	replies := waitForConfigurationResults(t, transcript, 1)
	assertConfigurationJSON(t, replies[0].Params, "[1,1]")

	const requests = 32
	var workers sync.WaitGroup
	for i := range requests {
		workers.Go(func() {
			if _, err := m.Completion(ctx, path, 0); err != nil {
				t.Errorf("completion: %v", err)
				return
			}
			value := i + 2
			settings := json.RawMessage(fmt.Sprintf(`{"left":%d,"right":%d}`, value, value))
			if err := m.SetConfiguration(settings); err != nil {
				t.Errorf("SetConfiguration: %v", err)
			}
		})
	}
	workers.Wait()
	for _, reply := range waitForConfigurationResults(t, transcript, requests+1)[1:] {
		values := decodeParams[[]int](t, reply)
		if len(values) != 2 || values[0] < 1 || values[0] > requests+1 || values[0] != values[1] {
			t.Errorf("configuration response %s does not represent one settings snapshot", reply.Params)
		}
	}
}

func waitForConfigurationResults(t *testing.T, transcript string, count int) []fakeEvent {
	t.Helper()
	var replies []fakeEvent
	waitFor(t, 5*time.Second, "configuration responses", func() bool {
		replies = matchingEvents(t, transcript, fakeConfigurationResult)
		return len(replies) >= count
	})
	if len(replies) != count {
		t.Fatalf("got %d configuration responses, want %d", len(replies), count)
	}
	return replies
}

func assertConfigurationNotifications(t *testing.T, transcript string, settings ...string) {
	t.Helper()
	notifications := matchingEvents(t, transcript, "workspace/didChangeConfiguration")
	if len(notifications) != len(settings) {
		t.Fatalf("got %d configuration notifications, want %d", len(notifications), len(settings))
	}
	for i, want := range settings {
		assertConfigurationJSON(t, notifications[i].Params, `{"settings":`+want+"}")
	}
}

func assertConfigurationJSON(t *testing.T, actual json.RawMessage, expected string) {
	t.Helper()
	var got, want any
	decoder := json.NewDecoder(strings.NewReader(string(actual)))
	decoder.UseNumber()
	if err := decoder.Decode(&got); err != nil {
		t.Fatalf("decode JSON %s: %v", actual, err)
	}
	decoder = json.NewDecoder(strings.NewReader(expected))
	decoder.UseNumber()
	if err := decoder.Decode(&want); err != nil {
		t.Fatalf("decode expected JSON %s: %v", expected, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s, want %s", actual, expected)
	}
}
