package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// ConfigOption is a configurable setting advertised for the session.
// CurrentValue is a string for a select setting or a bool for a boolean setting.
type ConfigOption struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Description  string               `json:"description"`
	Category     string               `json:"category"`
	Type         string               `json:"type"`
	CurrentValue any                  `json:"currentValue"`
	Options      []ConfigSelectOption `json:"-"`
	Groups       []ConfigSelectGroup  `json:"-"`
}

// ConfigSelectOption is an available value for a select setting.
type ConfigSelectOption struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ConfigSelectGroup names a group of available select values.
type ConfigSelectGroup struct {
	Group   string               `json:"group"`
	Name    string               `json:"name"`
	Options []ConfigSelectOption `json:"options"`
}

// UnmarshalJSON decodes the common fields and the flat or grouped choices.
func (o *ConfigOption) UnmarshalJSON(data []byte) error {
	type fields ConfigOption
	var wire struct {
		fields
		Options json.RawMessage `json:"options"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	option := ConfigOption(wire.fields)
	if option.Type == "select" && wire.Options != nil {
		if err := option.decodeChoices(wire.Options); err != nil {
			return err
		}
	}
	*o = option
	return nil
}

func (o *ConfigOption) decodeChoices(data json.RawMessage) error {
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	for _, item := range items {
		if err := o.addChoice(item); err != nil {
			return err
		}
	}
	return nil
}

func (o *ConfigOption) addChoice(data json.RawMessage) error {
	var item struct {
		ConfigSelectOption
		Group   *string              `json:"group"`
		Options []ConfigSelectOption `json:"options"`
	}
	if err := json.Unmarshal(data, &item); err != nil {
		return err
	}
	if item.Group != nil {
		o.Groups = append(o.Groups, ConfigSelectGroup{Group: *item.Group, Name: item.Name, Options: item.Options})
	} else {
		o.Options = append(o.Options, item.ConfigSelectOption)
	}
	return nil
}

// FindOption returns the first option in the requested category.
func FindOption(opts []ConfigOption, category string) (ConfigOption, bool) {
	for _, option := range opts {
		if option.Category == category {
			return option, true
		}
	}
	return ConfigOption{}, false
}

// Values returns a flat copy of the available choices in their listed order.
func (o ConfigOption) Values() []ConfigSelectOption {
	values := slices.Clone(o.Options)
	for _, group := range o.Groups {
		values = append(values, group.Options...)
	}
	return values
}

// SetConfigOption applies a string or boolean value and returns the complete
// updated list of session settings.
func (c *Conn) SetConfigOption(ctx context.Context, sessionID, configID string, value any) ([]ConfigOption, error) {
	params := map[string]any{"sessionId": sessionID, "configId": configID, "value": value}
	switch value.(type) {
	case string:
	case bool:
		params["type"] = "boolean"
	default:
		return nil, fmt.Errorf("acp: config option must be a string or bool, got %T", value)
	}
	var result struct {
		ConfigOptions []ConfigOption `json:"configOptions"`
	}
	if err := c.call(ctx, "session/set_config_option", params, &result); err != nil {
		return nil, err
	}
	return result.ConfigOptions, nil
}
