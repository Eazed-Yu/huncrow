package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"

	"github.com/Licoy/huncrow/internal/fsutil"
)

// SaveAIAgent saves a custom agent or a preset's overrides in ai.agents.
func SaveAIAgent(path, id string, agent AIAgent) error {
	if field, err := agent.Validate(id); err != nil {
		return fmt.Errorf("%s.%q.%s: %w", aiAgentsKey, id, field, err)
	}
	entry, err := json.Marshal(agent)
	if err != nil {
		return err
	}
	return updateAIAgent(path, id, entry)
}

// RemoveAIAgent removes a custom agent or a preset's overrides from ai.agents.
func RemoveAIAgent(path, id string) error {
	if err := validateAIAgentID(id); err != nil {
		return fmt.Errorf("%s.%q: %w", aiAgentsKey, id, err)
	}
	return updateAIAgent(path, id, nil)
}

// SaveAIDefaultAgent saves the preferred AI agent ID. An empty ID selects automatically.
func SaveAIDefaultAgent(path, id string) error {
	if err := validateAIDefaultAgent(id, nil); err != nil {
		return fmt.Errorf("%s: %w", aiDefaultAgentKey, err)
	}
	return updateAISetting(path, aiDefaultAgentKey, func(previous json.RawMessage) (json.RawMessage, error) {
		if previous == nil && id == "" {
			return nil, nil
		}
		return json.Marshal(id)
	})
}

func updateAIAgent(path, id string, entry json.RawMessage) error {
	return updateAISetting(path, aiAgentsKey, func(previous json.RawMessage) (json.RawMessage, error) {
		entries := make(map[string]json.RawMessage)
		if previous != nil {
			if err := json.Unmarshal(previous, &entries); err != nil {
				return nil, fmt.Errorf("%s: %w", aiAgentsKey, err)
			}
			if entries == nil {
				return nil, fmt.Errorf("%s: expected an agent object", aiAgentsKey)
			}
		}
		if entry == nil {
			if _, exists := entries[id]; !exists {
				return nil, nil
			}
			delete(entries, id)
		} else {
			entries[id] = entry
		}
		return json.Marshal(entries)
	})
}

func updateAISetting(path, key string, change func(json.RawMessage) (json.RawMessage, error)) error {
	source, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	if missing {
		source = []byte("{}\n")
	}
	file, warning := parseDocument(source)
	if warning != nil {
		return fmt.Errorf("%s:%d: %s", path, warning.Line, warning.Msg)
	}
	edits, err := file.editAISetting(key, change)
	if err != nil || len(edits) == 0 {
		return err
	}
	edited, ok := applyEdits(source, edits)
	if !ok {
		return fmt.Errorf("overlapping edits for %s", key)
	}
	if bytes.Equal(source, edited) {
		return nil
	}
	if _, warning := parseDocument(edited); warning != nil {
		return fmt.Errorf("edit %s at line %d: %s", key, warning.Line, warning.Msg)
	}
	_, err = fsutil.WriteFileAtomicChecked(path, edited, fsutil.AtomicWriteOptions{
		Perm: 0o600, NoReplace: missing,
		BeforeCommit: func() error {
			if missing {
				return nil
			}
			current, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) || err == nil && !bytes.Equal(source, current) {
				return fsutil.ErrDestinationChanged
			}
			return err
		},
	})
	return err
}

func (file document) editAISetting(key string, change func(json.RawMessage) (json.RawMessage, error)) ([]textEdit, error) {
	for _, property := range slices.Backward(file.properties) {
		if property.key != key {
			continue
		}
		value, err := change(property.value)
		if err != nil || value == nil {
			return nil, err
		}
		edits, ok := file.editProperty(property, fieldsByKey[key], value)
		if !ok {
			return nil, fmt.Errorf("could not edit %s", key)
		}
		return edits, nil
	}
	value, err := change(nil)
	if err != nil || value == nil {
		return nil, err
	}
	var edits []textEdit
	if len(file.properties) > 0 {
		edits = editComma(file.properties[len(file.properties)-1], true)
	}
	addition := "  " + strconv.Quote(key) + ": " + string(value)
	return append(edits, insertProperties(file.source, file.close, []string{addition}, file.hasTrailingComma())), nil
}
