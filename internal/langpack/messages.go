package langpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/egoist/mygo/i18n"
)

// sourceMessages maps message keys to their argument names and kinds.
type sourceMessages map[string]map[string]string

func readSource(src fs.FS, file string) (sourceMessages, error) {
	if src == nil {
		return nil, fmt.Errorf("read source %s: missing source filesystem", file)
	}
	data, err := fs.ReadFile(src, file)
	if err != nil {
		return nil, fmt.Errorf("read source %s: %w", file, err)
	}
	messages, err := decodeObject(data)
	if err != nil {
		return nil, fmt.Errorf("parse source %s: %w", file, err)
	}
	keys := make(sourceMessages, len(messages))
	for key, raw := range messages {
		if strings.HasPrefix(key, "@") {
			continue
		}
		message, _, err := parseMessage(raw)
		if err != nil {
			return nil, fmt.Errorf("parse source %s, key %q: %w", file, key, err)
		}
		args := message.Args()
		kinds := make(map[string]string, len(args))
		for _, arg := range args {
			kinds[arg.Name] = arg.Kind
		}
		keys[key] = kinds
	}
	return keys, nil
}

func decodeObject(data []byte) (map[string]json.RawMessage, error) {
	var messages map[string]json.RawMessage
	if err := json.Unmarshal(data, &messages); err != nil {
		return nil, err
	}
	if messages == nil {
		return nil, errors.New("expected a JSON object, got null")
	}
	return messages, nil
}

func decodeString(raw json.RawMessage) (string, error) {
	var value *string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	if value == nil {
		return "", errors.New("expected a JSON string, got null")
	}
	return *value, nil
}

func parseMessage(raw json.RawMessage) (*i18n.Message, Kind, error) {
	value, err := decodeString(raw)
	if err != nil {
		return nil, InvalidJSON, err
	}
	parsed, err := i18n.ParseMessage(value)
	if err != nil {
		return nil, InvalidMessage, err
	}
	return parsed, 0, nil
}

func validatePack(file candidate, data []byte, source sourceMessages) (Pack, []Problem) {
	messages, err := decodeObject(data)
	if err != nil {
		return Pack{}, []Problem{{File: file.file, Kind: InvalidJSON, Detail: err.Error()}}
	}
	var problems []Problem
	if locale, exists := messages["@@locale"]; exists {
		tag, err := decodeString(locale)
		switch {
		case err != nil:
			problems = append(problems, Problem{Kind: InvalidJSON, Detail: err.Error()})
		case !strings.EqualFold(tag, file.tag) || !validTag(tag):
			problems = append(problems, Problem{Kind: TagMismatch, Detail: tag})
		}
	}
	for key, raw := range messages {
		if !strings.HasPrefix(key, "@") {
			problems = append(problems, source.checkMessage(key, raw)...)
		}
	}
	if len(problems) != 0 {
		for i := range problems {
			problems[i].File = file.file
		}
		return Pack{}, problems
	}
	pack := Pack{Tag: file.tag, File: file.file, Data: data}
	for key := range source {
		if _, exists := messages[key]; !exists {
			pack.Missing++
		}
	}
	return pack, nil
}

func (source sourceMessages) checkMessage(key string, raw json.RawMessage) []Problem {
	var problems []Problem
	kinds, known := source[key]
	override := strings.HasPrefix(key, "mygo.")
	if !known && !override {
		problems = append(problems, Problem{Key: key, Kind: UnknownKey})
	}
	message, kind, err := parseMessage(raw)
	if err != nil {
		return append(problems, Problem{Key: key, Kind: kind, Detail: err.Error()})
	}
	if !known || override {
		return problems
	}
	for _, arg := range message.Args() {
		sourceKind, exists := kinds[arg.Name]
		if !exists || !compatibleKinds(sourceKind, arg.Kind) {
			problems = append(problems, Problem{Key: key, Kind: ArgMismatch, Detail: arg.Name})
		}
	}
	return problems
}

func compatibleKinds(source, translation string) bool {
	return source == translation || translation == "" || numericKind(source) && numericKind(translation)
}

func numericKind(kind string) bool {
	switch kind {
	case "number", "plural", "selectordinal":
		return true
	default:
		return false
	}
}
