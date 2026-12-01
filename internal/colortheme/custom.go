package colortheme

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func parseCustomTheme(fields map[string]json.RawMessage, fallbackName string) (Theme, error) {
	name := customString(fields["name"])
	if name == "" {
		name = fallbackName
	}
	id := customString(fields["id"])
	if id == "" {
		id = name
	}
	source := "custom"
	if customString(fields["source"]) == "vscode" {
		source = "vscode"
	}
	theme := Theme{ID: "user:" + themeIDSlug(id), Name: name, Source: source, Author: customString(fields["author"])}
	kind, light, dark, err := customSchemes(fields)
	if err != nil {
		return Theme{}, err
	}
	theme.Kind = kind
	if light != nil {
		theme.Light, err = parseCustomScheme(light, *huncrowLight)
		if err != nil {
			return Theme{}, fmt.Errorf("light palette: %w", err)
		}
	}
	if dark != nil {
		theme.Dark, err = parseCustomScheme(dark, *huncrowDark)
		if err != nil {
			return Theme{}, fmt.Errorf("dark palette: %w", err)
		}
	}
	return theme, nil
}

func customString(raw json.RawMessage) string {
	value, _ := jsonString(raw)
	return strings.TrimSpace(value)
}

func customSchemes(fields map[string]json.RawMessage) (Kind, json.RawMessage, json.RawMessage, error) {
	kind := Kind(customString(fields["kind"]))
	if fields["kind"] != nil && kind != KindLight && kind != KindDark && kind != KindDual {
		return "", nil, nil, fmt.Errorf("invalid theme kind %q", fields["kind"])
	}
	light, dark, palette := fields["light"], fields["dark"], fields["palette"]
	if palette != nil {
		if light != nil || dark != nil || kind == KindDual {
			return "", nil, nil, errors.New("palette requires a single scheme without light or dark fields")
		}
		if kind == "" {
			var colors map[string]json.RawMessage
			if err := json.Unmarshal(palette, &colors); err != nil {
				return "", nil, nil, fmt.Errorf("palette: %w", err)
			}
			base, _ := ParseHex(customString(colors["base"]))
			kind = inferVSCodeKind(map[string]Color{"editor.background": base})
		}
		if kind == KindLight {
			return kind, palette, nil, nil
		}
		return kind, nil, palette, nil
	}

	var actual Kind
	switch {
	case light != nil && dark != nil:
		actual = KindDual
	case light != nil:
		actual = KindLight
	case dark != nil:
		actual = KindDark
	default:
		return "", nil, nil, errors.New("missing light, dark, or palette field")
	}
	if kind != "" && kind != actual {
		return "", nil, nil, fmt.Errorf("kind %q does not match %q palette", kind, actual)
	}
	return actual, light, dark, nil
}

func parseCustomScheme(raw json.RawMessage, scheme Scheme) (*Scheme, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, errors.New("expected a color object")
	}
	if err := expandCustomColorFields(fields); err != nil {
		return nil, err
	}
	for _, binding := range schemeColorBindings(&scheme) {
		value, present := fields[binding.key]
		if !present {
			continue
		}
		color, ok := ParseHex(customString(value))
		if !ok {
			return nil, fmt.Errorf("invalid hex color for %q: %s", binding.key, value)
		}
		*binding.field = color
	}
	return &scheme, nil
}

func expandCustomColorFields(fields map[string]json.RawMessage) error {
	if raw, present := fields["syntax"]; present {
		var syntax map[string]json.RawMessage
		if err := json.Unmarshal(raw, &syntax); err != nil || syntax == nil {
			return errors.New("syntax must be a color object")
		}
		for key, value := range syntax {
			if err := addCustomColorField(fields, "syntax."+key, value); err != nil {
				return err
			}
		}
	}
	if raw, present := fields["ansi"]; present {
		var ansi []json.RawMessage
		if err := json.Unmarshal(raw, &ansi); err != nil || ansi == nil || len(ansi) > 16 {
			return errors.New("ansi must be an array of up to 16 hex colors")
		}
		for i, value := range ansi {
			if err := addCustomColorField(fields, fmt.Sprintf("ansi.%d", i), value); err != nil {
				return err
			}
		}
	}
	return nil
}

func addCustomColorField(fields map[string]json.RawMessage, key string, value json.RawMessage) error {
	if _, present := fields[key]; present {
		return fmt.Errorf("duplicate color %q", key)
	}
	fields[key] = value
	return nil
}

func marshalTheme(theme Theme) ([]byte, error) {
	document := struct {
		Format string         `json:"format"`
		ID     string         `json:"id"`
		Name   string         `json:"name"`
		Author string         `json:"author,omitempty"`
		Source string         `json:"source"`
		Kind   Kind           `json:"kind"`
		Light  map[string]any `json:"light,omitempty"`
		Dark   map[string]any `json:"dark,omitempty"`
	}{
		Format: "huncrow", ID: theme.ID, Name: theme.Name, Author: theme.Author,
		Source: theme.Source, Kind: theme.Kind,
		Light: customSchemeDocument(theme.Light), Dark: customSchemeDocument(theme.Dark),
	}
	data, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func customSchemeDocument(scheme *Scheme) map[string]any {
	if scheme == nil {
		return nil
	}
	ansi := make([]string, len(scheme.ANSI))
	for i, color := range scheme.ANSI {
		ansi[i] = color.Hex()
	}
	syntax := make(map[string]string)
	fields := map[string]any{"ansi": ansi, "syntax": syntax}
	for _, binding := range schemeColorBindings(scheme) {
		section, key, found := strings.Cut(binding.key, ".")
		if !found {
			fields[binding.key] = binding.field.Hex()
		} else if section == "syntax" {
			syntax[key] = binding.field.Hex()
		}
	}
	return fields
}
