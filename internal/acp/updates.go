package acp

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// SessionNotification is an update delivered for a session by the agent.
type SessionNotification struct {
	SessionID string
	Update    Update
}

// Update is the content of a session update notification.
type Update interface{ sessionUpdate() }

// UpdateMessageChunk is streamed message content. Role is user, agent, or thought.
type UpdateMessageChunk struct {
	Role    string       `json:"-"`
	Content ContentBlock `json:"content"`
}

// UpdateToolCall announces a new tool call and its initial state.
type UpdateToolCall struct {
	ToolCallID string             `json:"toolCallId"`
	Title      string             `json:"title"`
	Name       string             `json:"name"`
	Kind       string             `json:"kind"`
	Status     string             `json:"status"`
	Content    []ToolCallContent  `json:"content"`
	Locations  []ToolCallLocation `json:"locations"`
	RawInput   json.RawMessage    `json:"rawInput"`
	RawOutput  json.RawMessage    `json:"rawOutput"`
}

// UpdateToolCallUpdate modifies an existing tool call. Non-nil fields
// distinguish explicitly supplied empty strings or lists from omitted values.
type UpdateToolCallUpdate struct {
	ToolCallID string              `json:"toolCallId"`
	Title      *string             `json:"title,omitempty"`
	Name       *string             `json:"name,omitempty"`
	Kind       *string             `json:"kind,omitempty"`
	Status     *string             `json:"status,omitempty"`
	Content    *[]ToolCallContent  `json:"content,omitempty"`
	Locations  *[]ToolCallLocation `json:"locations,omitempty"`
	RawInput   json.RawMessage     `json:"rawInput,omitempty"`
	RawOutput  json.RawMessage     `json:"rawOutput,omitempty"`
}

// ToolCallContent is content produced by a tool. Type identifies a content
// block, diff, or terminal. Unknown types are preserved in Raw.
type ToolCallContent struct {
	Type       string          `json:"type"`
	Content    *ContentBlock   `json:"content,omitempty"`
	Path       string          `json:"path,omitempty"`
	OldText    *string         `json:"oldText,omitempty"`
	NewText    string          `json:"newText,omitempty"`
	TerminalID string          `json:"terminalId,omitempty"`
	Raw        json.RawMessage `json:"-"`
}

// UnmarshalJSON decodes known tool output and preserves unrecognized types.
func (c *ToolCallContent) UnmarshalJSON(data []byte) error {
	kind, err := contentType(data)
	if err != nil {
		return err
	}
	content := ToolCallContent{Type: kind}
	switch kind {
	case "content":
		var wire struct {
			Content *ContentBlock `json:"content"`
		}
		err = json.Unmarshal(data, &wire)
		content.Content = wire.Content
	case "diff":
		var wire struct {
			Path    string  `json:"path"`
			OldText *string `json:"oldText"`
			NewText string  `json:"newText"`
		}
		err = json.Unmarshal(data, &wire)
		content.Path, content.OldText, content.NewText = wire.Path, wire.OldText, wire.NewText
	case "terminal":
		var wire struct {
			TerminalID string `json:"terminalId"`
		}
		err = json.Unmarshal(data, &wire)
		content.TerminalID = wire.TerminalID
	default:
		content.Raw = bytes.Clone(data)
	}
	if err == nil {
		*c = content
	}
	return err
}

// ToolCallLocation is an optional line in a file affected by a tool.
type ToolCallLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

// UpdatePlan replaces the session's plan with its latest entries.
type UpdatePlan struct {
	Entries []PlanEntry `json:"entries"`
}

// PlanEntry describes one entry in the agent's plan.
type PlanEntry struct {
	Content  string `json:"content"`
	Priority string `json:"priority"`
	Status   string `json:"status"`
}

// UpdateAvailableCommands replaces the available slash commands.
type UpdateAvailableCommands struct {
	Commands []Command `json:"availableCommands"`
}

// Command is a slash command and its optional argument hint.
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputHint   string `json:"-"`
}

// UnmarshalJSON extracts the unstructured command argument hint.
func (c *Command) UnmarshalJSON(data []byte) error {
	type fields Command
	var wire struct {
		fields
		Input struct {
			Hint string `json:"hint"`
		} `json:"input"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*c = Command(wire.fields)
	c.InputHint = wire.Input.Hint
	return nil
}

// UpdateCurrentMode announces a change to the active legacy mode.
type UpdateCurrentMode struct {
	ModeID string `json:"currentModeId"`
}

// UpdateConfigOptions replaces the session's configurable settings.
type UpdateConfigOptions struct {
	Options []ConfigOption `json:"configOptions"`
}

// UpdateSessionInfo contains changed session metadata. HasTitle and
// HasUpdatedAt distinguish omission from an explicit null that clears a field.
// UpdatedAt contains the agent's timestamp as supplied on the wire.
type UpdateSessionInfo struct {
	Title        *string `json:"title"`
	UpdatedAt    *string `json:"updatedAt"`
	HasTitle     bool    `json:"-"`
	HasUpdatedAt bool    `json:"-"`
}

// UnmarshalJSON preserves the presence of nullable metadata fields.
func (u *UpdateSessionInfo) UnmarshalJSON(data []byte) error {
	var wire struct {
		Title     json.RawMessage `json:"title"`
		UpdatedAt json.RawMessage `json:"updatedAt"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	update := UpdateSessionInfo{HasTitle: wire.Title != nil, HasUpdatedAt: wire.UpdatedAt != nil}
	if update.HasTitle {
		if err := json.Unmarshal(wire.Title, &update.Title); err != nil {
			return err
		}
	}
	if update.HasUpdatedAt {
		if err := json.Unmarshal(wire.UpdatedAt, &update.UpdatedAt); err != nil {
			return err
		}
	}
	*u = update
	return nil
}

// UpdateUsage reports context tokens in use, the context window size and
// optional cumulative cost. Use the pointed-to cost from one goroutine at a time.
type UpdateUsage struct {
	Used int64      `json:"used"`
	Size int64      `json:"size"`
	Cost *UsageCost `json:"cost,omitempty"`
}

// UsageCost is an amount in the currency reported by the agent.
type UsageCost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
}

// UpdateUnknown preserves an unrecognized update kind and its original JSON.
type UpdateUnknown struct {
	Kind string
	Raw  json.RawMessage
}

func (UpdateMessageChunk) sessionUpdate()      {}
func (UpdateToolCall) sessionUpdate()          {}
func (UpdateToolCallUpdate) sessionUpdate()    {}
func (UpdatePlan) sessionUpdate()              {}
func (UpdateAvailableCommands) sessionUpdate() {}
func (UpdateCurrentMode) sessionUpdate()       {}
func (UpdateConfigOptions) sessionUpdate()     {}
func (UpdateSessionInfo) sessionUpdate()       {}
func (UpdateUsage) sessionUpdate()             {}
func (UpdateUnknown) sessionUpdate()           {}

func decodeSessionNotification(params json.RawMessage) (SessionNotification, error) {
	var wire struct {
		SessionID string          `json:"sessionId"`
		Update    json.RawMessage `json:"update"`
	}
	if err := json.Unmarshal(params, &wire); err != nil {
		return SessionNotification{}, err
	}
	if wire.SessionID == "" {
		return SessionNotification{}, fmt.Errorf("acp: session/update is missing sessionId")
	}
	update, err := decodeSessionUpdate(wire.Update)
	return SessionNotification{SessionID: wire.SessionID, Update: update}, err
}

func decodeSessionUpdate(raw json.RawMessage) (Update, error) {
	var header struct {
		Kind string `json:"sessionUpdate"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return nil, err
	}
	switch header.Kind {
	case "user_message_chunk", "agent_message_chunk", "agent_thought_chunk":
		role := map[string]string{"user_message_chunk": "user", "agent_message_chunk": "agent", "agent_thought_chunk": "thought"}[header.Kind]
		return decodeUpdate(raw, UpdateMessageChunk{Role: role})
	case "tool_call":
		return decodeUpdate(raw, UpdateToolCall{Kind: "other", Status: "pending"})
	case "tool_call_update":
		return decodeUpdate(raw, UpdateToolCallUpdate{})
	case "plan":
		return decodeUpdate(raw, UpdatePlan{})
	case "available_commands_update":
		return decodeUpdate(raw, UpdateAvailableCommands{})
	case "current_mode_update":
		return decodeUpdate(raw, UpdateCurrentMode{})
	case "config_option_update":
		return decodeUpdate(raw, UpdateConfigOptions{})
	case "session_info_update":
		return decodeUpdate(raw, UpdateSessionInfo{})
	case "usage_update":
		return decodeUsageUpdate(raw)
	default:
		return UpdateUnknown{Kind: header.Kind, Raw: raw}, nil
	}
}

func decodeUsageUpdate(raw json.RawMessage) (Update, error) {
	var wire struct {
		Used *int64 `json:"used"`
		Size *int64 `json:"size"`
		Cost *struct {
			Amount   *float64 `json:"amount"`
			Currency *string  `json:"currency"`
		} `json:"cost"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	if wire.Used == nil || wire.Size == nil || *wire.Used < 0 || *wire.Size < 0 {
		return nil, fmt.Errorf("acp: usage_update requires non-negative used and size")
	}
	update := UpdateUsage{Used: *wire.Used, Size: *wire.Size}
	if wire.Cost != nil {
		if wire.Cost.Amount == nil || wire.Cost.Currency == nil {
			return nil, fmt.Errorf("acp: usage_update cost requires amount and currency")
		}
		update.Cost = &UsageCost{Amount: *wire.Cost.Amount, Currency: *wire.Cost.Currency}
	}
	return update, nil
}

func decodeUpdate[T Update](raw json.RawMessage, update T) (Update, error) {
	if err := json.Unmarshal(raw, &update); err != nil {
		return nil, err
	}
	return update, nil
}
