package lsp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// SetConfiguration replaces the settings tree that answers
// workspace/configuration. settings must be a JSON object such as
// {"python":{"pythonPath":"/x/bin/python"}}; nil clears it. Running servers
// receive workspace/didChangeConfiguration. Safe for concurrent use and may
// be called before or after servers start.
func (m *Manager) SetConfiguration(settings json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		return nil
	}
	normalized, err := normalizeConfiguration(settings)
	if err != nil {
		return err
	}
	if bytes.Equal(m.configuration, normalized) {
		return nil
	}
	m.configuration = normalized
	const method = "workspace/didChangeConfiguration"
	params := map[string]json.RawMessage{"settings": normalized}
	for _, s := range m.servers {
		if s.session == nil {
			continue
		}
		if err := s.session.rpc.notify(method, params); err != nil {
			m.enqueueEvent(func() { m.report(fmt.Errorf("lsp: %s: %w", method, err)) })
		}
	}
	return nil
}

// configurationSnapshot returns a shared, immutable copy of the current settings.
func (m *Manager) configurationSnapshot() json.RawMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.configuration
}

func normalizeConfiguration(settings json.RawMessage) (json.RawMessage, error) {
	if settings == nil {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(settings))
	decoder.UseNumber()
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		return nil, fmt.Errorf("lsp: decode configuration: %w", err)
	}
	if object == nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		return nil, errors.New("lsp: configuration must be a single JSON object")
	}
	return json.Marshal(object)
}

func configurationSection(settings json.RawMessage, section string) json.RawMessage {
	if section == "" || settings == nil {
		return settings
	}
	value := settings
	for key := range strings.SplitSeq(section, ".") {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(value, &object); err != nil {
			return nil
		}
		value = object[key]
		if value == nil {
			return nil
		}
	}
	return value
}
