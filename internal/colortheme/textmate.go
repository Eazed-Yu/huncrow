package colortheme

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
)

type textMateRule struct {
	Scope    textMateScopes
	Settings vscodeColorValues
}

type textMateScopes []string

func (scopes *textMateScopes) UnmarshalJSON(data []byte) error {
	if scope, ok := jsonString(data); ok {
		if scope != "" {
			*scopes = []string{scope}
		}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(scopes))
}

type plistValue struct {
	XMLName  xml.Name
	Text     string       `xml:",chardata"`
	Children []plistValue `xml:",any"`
}

func isTextMateTheme(data []byte) bool {
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	return len(data) != 0 && data[0] == '<'
}

func decodeTextMateTheme(data []byte) (vscodeDocument, error) {
	var root plistValue
	if err := xml.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &root); err != nil {
		return vscodeDocument{}, err
	}
	if root.XMLName.Local != "plist" || len(root.Children) != 1 {
		return vscodeDocument{}, errors.New("expected a TextMate plist")
	}
	props, err := plistDictionary(root.Children[0])
	if err != nil {
		return vscodeDocument{}, err
	}
	settings := props["settings"]
	if settings.XMLName.Local != "array" {
		return vscodeDocument{}, errors.New("expected a TextMate settings array")
	}
	doc := vscodeDocument{Name: props["name"].Text, Author: props["author"].Text}
	for i, value := range settings.Children {
		rule, err := plistTextMateRule(value)
		if err != nil {
			return vscodeDocument{}, fmt.Errorf("TextMate rule %d: %w", i, err)
		}
		doc.Settings = append(doc.Settings, rule)
	}
	return doc, nil
}

func plistDictionary(value plistValue) (map[string]plistValue, error) {
	if value.XMLName.Local != "dict" || len(value.Children)%2 != 0 {
		return nil, errors.New("expected a TextMate property dictionary")
	}
	fields := make(map[string]plistValue, len(value.Children)/2)
	for i := 0; i < len(value.Children); i += 2 {
		key := value.Children[i]
		if key.XMLName.Local != "key" {
			return nil, errors.New("expected a TextMate property key")
		}
		fields[key.Text] = value.Children[i+1]
	}
	return fields, nil
}

func plistTextMateRule(value plistValue) (textMateRule, error) {
	fields, err := plistDictionary(value)
	if err != nil {
		return textMateRule{}, err
	}
	var rule textMateRule
	switch scope := fields["scope"]; scope.XMLName.Local {
	case "string":
		if scope.Text != "" {
			rule.Scope = append(rule.Scope, scope.Text)
		}
	case "array":
		for _, part := range scope.Children {
			if part.XMLName.Local != "string" {
				return textMateRule{}, errors.New("expected a TextMate scope string")
			}
			rule.Scope = append(rule.Scope, part.Text)
		}
	case "":
	default:
		return textMateRule{}, errors.New("expected a TextMate scope string or array")
	}
	if settings, ok := fields["settings"]; ok {
		colors, err := plistDictionary(settings)
		if err != nil {
			return textMateRule{}, err
		}
		rule.Settings = make(vscodeColorValues, len(colors))
		for key, value := range colors {
			if value.XMLName.Local == "string" {
				rule.Settings[key] = value.Text
			}
		}
	}
	return rule, nil
}
