package agents

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"

	"github.com/Licoy/huncrow/internal/acp"
)

func clonePtr[T any](value *T) *T {
	if value == nil {
		return nil
	}
	return new(*value)
}

func cloneBlock(block acp.ContentBlock) acp.ContentBlock {
	block.Size = clonePtr(block.Size)
	block.Resource = clonePtr(block.Resource)
	block.Raw = bytes.Clone(block.Raw)
	return block
}

func cloneToolContent(content []acp.ToolCallContent) []acp.ToolCallContent {
	cloned := slices.Clone(content)
	for i := range cloned {
		if block := cloned[i].Content; block != nil {
			cloned[i].Content = new(cloneBlock(*block))
		}
		cloned[i].OldText = clonePtr(cloned[i].OldText)
		cloned[i].Raw = bytes.Clone(cloned[i].Raw)
	}
	return cloned
}

func cloneLocations(locations []acp.ToolCallLocation) []acp.ToolCallLocation {
	cloned := slices.Clone(locations)
	for i := range cloned {
		cloned[i].Line = clonePtr(cloned[i].Line)
	}
	return cloned
}

func cloneOptions(options []acp.ConfigOption) []acp.ConfigOption {
	cloned := slices.Clone(options)
	for i := range cloned {
		option := &cloned[i]
		option.CurrentValue = cloneConfigValue(option.CurrentValue)
		option.Options = slices.Clone(option.Options)
		option.Groups = slices.Clone(option.Groups)
		for j := range option.Groups {
			option.Groups[j].Options = slices.Clone(option.Groups[j].Options)
		}
	}
	return cloned
}

// The ACP decoder accepts any JSON value even for future option types.
func cloneConfigValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		cloned := maps.Clone(v)
		for key, item := range cloned {
			cloned[key] = cloneConfigValue(item)
		}
		return cloned
	case []any:
		cloned := slices.Clone(v)
		for i, item := range v {
			cloned[i] = cloneConfigValue(item)
		}
		return cloned
	case json.RawMessage:
		return bytes.Clone(v)
	default:
		return value
	}
}

func setSyntheticOptionCurrent(options []acp.ConfigOption, id, value string) ([]acp.ConfigOption, bool) {
	for i, option := range options {
		if option.ID == id && option.CurrentValue != value {
			cloned := slices.Clone(options)
			cloned[i].CurrentValue = value
			return cloned, true
		}
	}
	return options, false
}
