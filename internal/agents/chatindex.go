package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Licoy/huncrow/internal/fsutil"
)

const chatHistoryLimit = 100

// ChatRecord describes a local index entry for a conversation stored by an agent.
type ChatRecord struct {
	AgentID   string    `json:"agent"`
	SessionID string    `json:"session"`
	Title     string    `json:"title"`
	Root      string    `json:"root"`
	UpdatedAt time.Time `json:"updated"`
}

// ChatIndex persists conversation history and is safe for concurrent use.
// Callers writing to the same path should share an instance.
type ChatIndex struct {
	mu      sync.RWMutex
	path    string
	records []ChatRecord
}

// OpenChatIndex loads the index at path. Missing files start empty. If the JSON
// is corrupt, it returns an empty, usable index alongside the decoding error.
func OpenChatIndex(path string) (*ChatIndex, error) {
	x := &ChatIndex{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return x, nil
	}
	if err != nil {
		return nil, err
	}
	var records []ChatRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return x, fmt.Errorf("decode chat index %q: %w", path, err)
	}
	x.records = retainRecentChats(records)
	return x, nil
}

// List returns a snapshot of the workspace history in descending update order.
func (x *ChatIndex) List(root string) []ChatRecord {
	x.mu.RLock()
	defer x.mu.RUnlock()

	var records []ChatRecord
	for _, r := range x.records {
		if r.Root == root {
			records = append(records, r)
		}
	}
	return records
}

// Upsert persists a record keyed by agent and session, preserving its title
// when the supplied title is empty.
func (x *ChatIndex) Upsert(r ChatRecord) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	records := slices.Clone(x.records)
	if i := x.recordIndex(r.AgentID, r.SessionID); i >= 0 {
		title := records[i].Title
		records[i] = r
		if r.Title == "" {
			records[i].Title = title
		}
	} else {
		records = append(records, r)
	}
	return x.save(retainRecentChats(records))
}

// Remove persists the removal of an agent's session, if present.
func (x *ChatIndex) Remove(agentID, sessionID string) error {
	x.mu.Lock()
	defer x.mu.Unlock()

	i := x.recordIndex(agentID, sessionID)
	if i < 0 {
		return nil
	}
	return x.save(slices.Delete(slices.Clone(x.records), i, i+1))
}

func (x *ChatIndex) recordIndex(agentID, sessionID string) int {
	return slices.IndexFunc(x.records, func(r ChatRecord) bool {
		return r.AgentID == agentID && r.SessionID == sessionID
	})
}

// retainRecentChats sorts and trims a private slice in place.
func retainRecentChats(records []ChatRecord) []ChatRecord {
	slices.SortStableFunc(records, func(a, b ChatRecord) int {
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	counts := make(map[string]int)
	return slices.DeleteFunc(records, func(r ChatRecord) bool {
		counts[r.Root]++
		return counts[r.Root] > chatHistoryLimit
	})
}

func (x *ChatIndex) save(records []ChatRecord) error {
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(x.path), 0o700); err != nil {
		return err
	}
	staged, err := fsutil.WriteFileAtomicChecked(x.path, append(data, '\n'), fsutil.AtomicWriteOptions{Perm: 0o600})
	if err != nil {
		if staged == nil {
			return err
		}
		// A directory sync or cleanup can fail after the staged file is published.
		current, statErr := os.Lstat(x.path)
		if statErr != nil || !os.SameFile(staged, current) {
			return errors.Join(err, statErr)
		}
	}
	x.records = records
	return err
}
