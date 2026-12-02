package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Built-in AI agent IDs. These entries may omit a command in settings.
const (
	AIAgentClaudeCode  = "claude-code"
	AIAgentCodex       = "codex"
	AIAgentAntigravity = "antigravity"
	AIAgentOpenCode    = "opencode"
	AIAgentGemini      = "gemini"
	AIAgentQwenCode    = "qwen-code"
	AIAgentCopilot     = "copilot"
	AIAgentKimi        = "kimi"
)

var aiAgentID = regexp.MustCompile(`^[a-z0-9._-]+$`)

// AIAgent configures a custom agent or a built-in agent's overrides.
// Callers must synchronize shared access to its mutable fields.
type AIAgent struct {
	Name     string            `json:"name,omitempty"`
	Command  []string          `json:"command,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Disabled bool              `json:"disabled,omitempty"`
	// Options holds the agent's ACP session config choices (option ID to
	// value), applied to its new chats.
	Options map[string]string `json:"options,omitempty"`
}

// Clone returns a copy sharing no slices or maps.
func (a AIAgent) Clone() AIAgent {
	a.Command = slices.Clone(a.Command)
	a.Env = maps.Clone(a.Env)
	a.Options = maps.Clone(a.Options)
	return a
}

// Validate returns the field name and error for the first invalid value.
func (a AIAgent) Validate(id string) (field string, err error) {
	if err := validateAIAgentID(id); err != nil {
		return "id", err
	}
	if len(a.Command) == 0 && !isAIAgentPreset(id) {
		return "command", errors.New("custom agents require a command")
	}
	if len(a.Command) > 0 && a.Command[0] == "" {
		return "command", errors.New("expected a non-empty executable")
	}
	if slices.ContainsFunc(a.Command, func(arg string) bool { return strings.ContainsRune(arg, '\x00') }) {
		return "command", errors.New("expected command arguments without NUL")
	}
	if err := validateTerminalEnv(a.Env, nil); err != nil {
		return "env", err
	}
	for id, value := range a.Options {
		if id == "" || value == "" {
			return "options", errors.New("expected non-empty option IDs and values")
		}
	}
	return "", nil
}

func isAIAgentPreset(id string) bool {
	switch id {
	case AIAgentClaudeCode, AIAgentCodex, AIAgentAntigravity, AIAgentOpenCode, AIAgentGemini, AIAgentQwenCode, AIAgentCopilot, AIAgentKimi:
		return true
	}
	return false
}

func validateAIAgentID(id string) error {
	if !aiAgentID.MatchString(id) {
		return errors.New("expected a non-empty agent ID containing only [a-z0-9._-]")
	}
	return nil
}

func validateAIDefaultAgent(id string, _ []byte) error {
	if id == "" {
		return nil
	}
	return validateAIAgentID(id)
}

func validateAIAgents(agents map[string]AIAgent, _ []byte) error {
	for _, id := range slices.Sorted(maps.Keys(agents)) {
		if field, err := agents[id].Validate(id); err != nil {
			return fmt.Errorf("%q.%s: %w", id, field, err)
		}
	}
	return nil
}

func equivalentAIAgent(raw, value []byte) bool {
	if bytes.Equal(raw, value) || equivalentJSON(raw, value) {
		return true
	}
	if containsNull(raw) {
		return false
	}
	var previous *AIAgent
	if err := json.Unmarshal(raw, &previous); err != nil || previous == nil {
		return false
	}
	encoded, err := json.Marshal(previous)
	return err == nil && bytes.Equal(value, encoded)
}
