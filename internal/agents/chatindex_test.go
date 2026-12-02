package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestChatIndexRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "chat-index.json")
	x := openTestChatIndex(t, path)
	if got := x.List("root"); len(got) != 0 {
		t.Fatalf("missing index returned %v", got)
	}
	older := ChatRecord{AgentID: "codex", SessionID: "session", Title: "Earlier", Root: "root", UpdatedAt: time.Unix(1, 0).UTC()}
	newer := ChatRecord{AgentID: "other", SessionID: "session", Title: "Later", Root: "root", UpdatedAt: time.Unix(2, 0).UTC()}
	elsewhere := ChatRecord{AgentID: "codex", SessionID: "elsewhere", Root: "other-root", UpdatedAt: time.Unix(3, 0).UTC()}
	upsertTestChats(t, x, newer, elsewhere, older)
	x = openTestChatIndex(t, path)
	if got := x.List("root"); !slices.Equal(got, []ChatRecord{newer, older}) {
		t.Fatalf("workspace history = %#v", got)
	}
	got := x.List("other-root")
	if !slices.Equal(got, []ChatRecord{elsewhere}) {
		t.Fatalf("other workspace history = %#v", got)
	}
	got[0].Title = "modified by caller"
	if got := x.List("other-root"); !slices.Equal(got, []ChatRecord{elsewhere}) {
		t.Fatalf("list mutation changed index: %#v", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Fatalf("index permissions = %o, want 600", mode)
		}
	}
}

func TestChatIndexPreservesTitleAndRemovesByKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat-index.json")
	x := openTestChatIndex(t, path)
	r := ChatRecord{AgentID: "codex", SessionID: "session", Title: "Original", Root: "root", UpdatedAt: time.Unix(1, 0).UTC()}
	other := ChatRecord{AgentID: "other", SessionID: "session", Root: "root", UpdatedAt: time.Unix(2, 0).UTC()}
	upsertTestChats(t, x, r, other)
	r.Title, r.Root, r.UpdatedAt = "", "new-root", time.Unix(3, 0).UTC()
	upsertTestChats(t, x, r)
	r.Title = "Original"
	if got := x.List("new-root"); !slices.Equal(got, []ChatRecord{r}) {
		t.Fatalf("moved record = %#v, want %#v", got, r)
	}
	if got := x.List("root"); !slices.Equal(got, []ChatRecord{other}) {
		t.Fatalf("old workspace after move = %#v", got)
	}
	r.Title = "Renamed"
	upsertTestChats(t, x, r)
	x = openTestChatIndex(t, path)
	if got := x.List("new-root"); !slices.Equal(got, []ChatRecord{r}) {
		t.Fatalf("renamed record = %#v, want %#v", got, r)
	}
	if err := x.Remove(r.AgentID, r.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := x.Remove(r.AgentID, r.SessionID); err != nil {
		t.Fatal(err)
	}
	x = openTestChatIndex(t, path)
	if got := x.List("new-root"); len(got) != 0 {
		t.Fatalf("removed record still present: %#v", got)
	}
	if got := x.List("root"); !slices.Equal(got, []ChatRecord{other}) {
		t.Fatalf("unrelated record after removal = %#v", got)
	}
	if err := x.Remove(other.AgentID, other.SessionID); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != "[]" {
		t.Fatalf("empty saved index = %q, want []", got)
	}
}

func TestChatIndexRetainsNewestPerRoot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat-index.json")
	x := openTestChatIndex(t, path)
	other := ChatRecord{AgentID: "codex", SessionID: "other", Root: "other-root", UpdatedAt: time.Unix(0, 0).UTC()}
	upsertTestChats(t, x, other)
	for n := range 105 {
		upsertTestChats(t, x, ChatRecord{AgentID: "codex", SessionID: strconv.Itoa(n), Root: "root", UpdatedAt: time.Unix(int64(n), 0).UTC()})
	}
	upsertTestChats(t, x, ChatRecord{AgentID: "codex", SessionID: "late-old", Root: "root", UpdatedAt: time.Unix(-1, 0).UTC()})
	for _, index := range []*ChatIndex{x, openTestChatIndex(t, path)} {
		got := index.List("root")
		if len(got) != 100 {
			t.Fatalf("workspace history length = %d, want 100", len(got))
		}
		for i, r := range got {
			if want := strconv.Itoa(104 - i); r.SessionID != want {
				t.Fatalf("record %d = %q, want %q", i, r.SessionID, want)
			}
		}
		if got := index.List("other-root"); !slices.Equal(got, []ChatRecord{other}) {
			t.Fatalf("other workspace after eviction = %#v", got)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved []ChatRecord
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 101 {
		t.Fatalf("saved history length = %d, want 101 across two workspaces", len(saved))
	}
}

func TestChatIndexLoadsUnsortedHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat-index.json")
	var records []ChatRecord
	for n := range 101 {
		records = append(records, ChatRecord{AgentID: "codex", SessionID: strconv.Itoa(n), Root: "root", UpdatedAt: time.Unix(int64(n), 0).UTC()})
	}
	data, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got := openTestChatIndex(t, path).List("root")
	if len(got) != 100 || got[0].SessionID != "100" || got[99].SessionID != "1" {
		t.Fatalf("loaded history has incorrect order or length: %#v", got)
	}
}

func TestChatIndexCorruptFile(t *testing.T) {
	for name, data := range map[string]string{
		"syntax": "[",
		"record": `[{"agent":"codex","session":"partial","root":"root"},{"updated":"bad time"}]`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "chat-index.json")
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			x, err := OpenChatIndex(path)
			if x == nil || err == nil {
				t.Fatalf("OpenChatIndex = (%v, %v), want usable index and a decode error", x, err)
			}
			if got := x.List("root"); len(got) != 0 {
				t.Fatalf("corrupt index returned partial history: %#v", got)
			}
			r := ChatRecord{AgentID: "codex", SessionID: "new", Root: "root", UpdatedAt: time.Unix(1, 0).UTC()}
			upsertTestChats(t, x, r)
			if got := openTestChatIndex(t, path).List("root"); !slices.Equal(got, []ChatRecord{r}) {
				t.Fatalf("recovered index = %#v", got)
			}
		})
	}
}

func TestChatIndexConcurrentUpsert(t *testing.T) {
	const count = 25
	path := filepath.Join(t.TempDir(), "chat-index.json")
	x := openTestChatIndex(t, path)
	var work sync.WaitGroup
	for i := range count {
		work.Go(func() {
			r := ChatRecord{AgentID: "codex", SessionID: strconv.Itoa(i), Root: "root", UpdatedAt: time.Unix(int64(i), 0).UTC()}
			if err := x.Upsert(r); err != nil {
				t.Errorf("Upsert %q: %v", r.SessionID, err)
				return
			}
			if !slices.Contains(x.List("root"), r) {
				t.Errorf("history missing record %q after upsert", r.SessionID)
			}
		})
	}
	work.Wait()
	if got := openTestChatIndex(t, path).List("root"); len(got) != count || !slices.Equal(got, x.List("root")) {
		t.Fatalf("saved history differs from %d expected records: %#v", count, got)
	}
}

func TestChatIndexFailedWriteKeepsRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat-index.json")
	x := openTestChatIndex(t, path)
	r := ChatRecord{AgentID: "codex", SessionID: "session", Title: "Original", Root: "root", UpdatedAt: time.Unix(1, 0).UTC()}
	upsertTestChats(t, x, r)
	previous := path + ".previous"
	if err := os.Rename(path, previous); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	updated := r
	updated.Title = "Failed update"
	if err := x.Upsert(updated); err == nil {
		t.Error("Upsert succeeded with a directory as the destination")
	}
	if err := x.Remove(r.AgentID, r.SessionID); err == nil {
		t.Error("Remove succeeded with a directory as the destination")
	}
	if got := x.List("root"); !slices.Equal(got, []ChatRecord{r}) {
		t.Fatalf("history changed after failed writes: %#v", got)
	}
	if got := openTestChatIndex(t, previous).List("root"); !slices.Equal(got, []ChatRecord{r}) {
		t.Fatalf("previous index changed after failed writes: %#v", got)
	}
}

func openTestChatIndex(t *testing.T, path string) *ChatIndex {
	t.Helper()
	x, err := OpenChatIndex(path)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func upsertTestChats(t *testing.T, x *ChatIndex, records ...ChatRecord) {
	t.Helper()
	for _, r := range records {
		if err := x.Upsert(r); err != nil {
			t.Fatalf("Upsert %q: %v", r.SessionID, err)
		}
	}
}
