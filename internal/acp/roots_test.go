package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

const filesystemScriptEnv = "HUNCROW_ACP_TEST_FILESYSTEM_SCRIPT"

type filesystemStep struct {
	Method string
	Params json.RawMessage
	Result json.RawMessage
	Code   int
}

func TestFilesystemCallbacks(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	sibling := filepath.Join(base, "workspace-other")
	for _, dir := range []string{root, sibling} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	source := filepath.Join(root, "source.txt")
	if err := os.WriteFile(source, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	newTarget := filepath.Join(root, "new-directory", "target.txt")
	nativeTraversal := root + string(filepath.Separator) + ".." + string(filepath.Separator) + "outside.txt"
	line, limit := 2, 3
	script := []filesystemStep{
		{"fs/read_text_file", testJSON(ReadTextFileRequest{SessionID: "session", Path: source, Line: &line, Limit: &limit}), testJSON(map[string]string{"content": "hello"}), 0},
		{"fs/write_text_file", testJSON(WriteTextFileRequest{SessionID: "session", Path: newTarget, Content: "created"}), testJSON(struct{}{}), 0},
		{"fs/write_text_file", testJSON(WriteTextFileRequest{SessionID: "session", Path: source, Content: ""}), testJSON(struct{}{}), 0},
		rejectedRead("relative.txt"),
		rejectedRead(nativeTraversal),
		rejectedRead(filepath.Join(sibling, "outside.txt")),
		{"fs/write_text_file", testJSON(map[string]string{"sessionId": "session", "path": newTarget}), nil, -32602},
		{"terminal/create", testJSON(struct{}{}), nil, -32601},
	}
	client := filesystemClient(t, root)
	runFilesystemAgent(t, client, []string{root}, script)
	for path, want := range map[string]string{newTarget: "created", source: ""} {
		content, err := os.ReadFile(path)
		if err != nil || string(content) != want {
			t.Errorf("read %q got (%q, %v), want (%q, nil)", path, content, err, want)
		}
	}
	t.Run("deny without roots", func(t *testing.T) {
		runFilesystemAgent(t, callbackClient{}, nil, []filesystemStep{rejectedRead(source)})
	})
}

func TestFilesystemSymlinkEscape(t *testing.T) {
	root, otherRoot := t.TempDir(), t.TempDir()
	outsideDir := filepath.Join(otherRoot, "subdir")
	if err := os.Mkdir(outsideDir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "escape")
	makeTestSymlink(t, outsideDir, link)
	dangling := filepath.Join(root, "dangling")
	makeTestSymlink(t, filepath.Join(otherRoot, "not-present"), dangling)
	script := []filesystemStep{
		rejectedRead(filepath.Join(link, "outside.txt")),
		rejectedRead(link + string(filepath.Separator) + ".." + string(filepath.Separator) + "outside.txt"),
		rejectedRead(dangling),
		rejectedRead(filepath.Join(dangling, "nested", "outside.txt")),
		{"fs/write_text_file", testJSON(WriteTextFileRequest{SessionID: "session", Path: filepath.Join(link, "outside.txt"), Content: "blocked"}), nil, -32602},
	}
	runFilesystemAgent(t, callbackClient{}, []string{root, otherRoot}, script)
}

func TestFilesystemRootAlias(t *testing.T) {
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "workspace-alias")
	makeTestSymlink(t, root, alias)
	subdir := filepath.Join(root, "subdir")
	if err := os.Mkdir(subdir, 0o700); err != nil {
		t.Fatal(err)
	}
	makeTestSymlink(t, subdir, filepath.Join(root, "inside"))
	roots, err := newFileRoots([]string{alias})
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(alias, "inside", "missing", "file.txt"),
		filepath.Join(canonical, "inside", "missing", "file.txt"),
	} {
		want := filepath.Join(canonical, "subdir", "missing", "file.txt")
		if got, err := roots.resolve(path); got != want || err != nil {
			t.Errorf("resolve(%q) = (%q, %v), want (%q, nil)", path, got, err, want)
		}
	}
}

func filesystemClient(t *testing.T, root string) Client {
	t.Helper()
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return callbackClient{
		read: func(_ context.Context, req ReadTextFileRequest) (string, error) {
			if req.SessionID != "session" || req.Path != filepath.Join(canonical, "source.txt") || req.Line == nil || *req.Line != 2 || req.Limit == nil || *req.Limit != 3 {
				return "", fmt.Errorf("unexpected callback request %+v", req)
			}
			data, err := os.ReadFile(req.Path)
			return string(data), err
		},
		write: func(_ context.Context, req WriteTextFileRequest) error {
			if req.SessionID != "session" || !relativeWithin(canonical, req.Path) {
				return fmt.Errorf("unexpected callback request %+v", req)
			}
			if err := os.MkdirAll(filepath.Dir(req.Path), 0o700); err != nil {
				return err
			}
			return os.WriteFile(req.Path, []byte(req.Content), 0o600)
		},
	}
}

func rejectedRead(path string) filesystemStep {
	return filesystemStep{Method: "fs/read_text_file", Params: testJSON(ReadTextFileRequest{SessionID: "session", Path: path}), Code: -32602}
}

func runFilesystemAgent(t *testing.T, client Client, roots []string, script []filesystemStep) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	spec := fakeSpec(t, "callbacks-filesystem")
	spec.Env = append(spec.Env, filesystemScriptEnv+"="+string(testJSON(script)))
	conn := startCallbackAgent(t, ctx, spec, client, WithRoots(roots))
	checkPrompt(t, ctx, conn, StopEndTurn)
}

func fakeFilesystemCallbacks(w *testWire) error {
	prompt, err := expectCallbackMethod(w, "session/prompt")
	if err != nil {
		return err
	}
	var script []filesystemStep
	if err := json.Unmarshal([]byte(os.Getenv(filesystemScriptEnv)), &script); err != nil {
		return err
	}
	for index, step := range script {
		id := testJSON(fmt.Sprintf("filesystem-%d", index))
		if err := w.send(testMessage{ID: id, Method: step.Method, Params: step.Params}); err != nil {
			return err
		}
		msg, err := w.receive()
		if err != nil {
			return err
		}
		if !slices.Equal(msg.ID, id) {
			return fmt.Errorf("response ID %s, want %s", msg.ID, id)
		}
		if step.Code != 0 {
			if msg.Error == nil || msg.Error.Code != step.Code {
				return fmt.Errorf("%s %s: got error %v, want code %d", step.Method, step.Params, msg.Error, step.Code)
			}
		} else if msg.Error != nil || !slices.Equal(msg.Result, step.Result) {
			return fmt.Errorf("%s: got result=%s error=%v, want %s", step.Method, msg.Result, msg.Error, step.Result)
		}
	}
	return w.send(testMessage{ID: prompt.ID, Result: testJSON(map[string]string{"stopReason": "end_turn"})})
}

func makeTestSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink fixture unavailable: %v", err)
		}
		t.Fatal(err)
	}
}
