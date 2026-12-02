package gitx

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBlameCommittedAndBuffer(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	old, rel := "old é file.txt", "new é file.txt"
	if runtime.GOOS != "windows" {
		old, rel = "old \"é\tfile.txt", "new\n\\ é file.txt"
	}
	putGitFile(t, repo, old, "first stable line\nsecond stable line\nthird stable line\n")
	oldDate := "2023-01-01T12:00:00+05:30"
	root := historyFixtureCommit(t, repo, oldDate, "root from Alice", "Alice <alice@example.test>")
	repoGit(t, repo, "mv", "--", old, rel)
	rename := historyFixtureCommit(t, repo, "", "rename old file", "")
	putGitFile(t, repo, rel, "first stable line\nsecond revised line\nthird stable line\n")
	tip := historyFixtureCommit(t, repo, "", "change the second line", "")
	putGitFile(t, repo, rel, "unsaved on disk\n")

	annotation, err := repo.Blame(ctx, rel, BlameOptions{Rev: tip})
	if err != nil {
		t.Fatal(err)
	}
	if len(annotation.Lines) != 3 || annotation.Lines[0] != (BlameLine{Commit: root, OrigPath: old}) ||
		annotation.Lines[1] != (BlameLine{Line: 1, Commit: tip, OrigLine: 1, OrigPath: rel}) ||
		annotation.Lines[2] != (BlameLine{Line: 2, Commit: root, OrigLine: 2, OrigPath: old}) {
		t.Fatalf("blame lines = %+v", annotation.Lines)
	}
	rootMeta := annotation.Commits[root]
	if rootMeta.Hash != root || rootMeta.Short != root[:7] || rootMeta.Subject != "root from Alice" ||
		rootMeta.Author != "Alice" || rootMeta.Email != "alice@example.test" || rootMeta.When.Format(time.RFC3339) != oldDate ||
		rootMeta.Previous != "" || rootMeta.PreviousPath != "" {
		t.Errorf("boundary commit metadata = %+v", rootMeta)
	}
	if got := annotation.Commits[tip]; got.Previous != rename || got.PreviousPath != rel {
		t.Errorf("commit metadata previous = %s %q, want %s %q", got.Previous, got.PreviousPath, rename, rel)
	}
	buffer := []byte("only in buffer\nfirst stable line\nsecond revised line\nthird stable line")
	dirty, err := repo.Blame(ctx, rel, BlameOptions{Contents: buffer})
	if err != nil {
		t.Fatal(err)
	}
	zero := strings.Repeat("0", len(tip))
	if len(dirty.Lines) != 4 || dirty.Lines[0] != (BlameLine{Commit: zero, Uncommitted: true, OrigPath: rel}) ||
		dirty.Lines[1] != (BlameLine{Line: 1, Commit: root, OrigPath: old}) || dirty.Lines[2].Commit != tip {
		t.Errorf("buffer blame = %+v", dirty.Lines)
	}
	if got := dirty.Commits[zero]; got.Previous != tip || got.PreviousPath != rel {
		t.Errorf("uncommitted metadata = %+v", got)
	}
	working, err := repo.Blame(ctx, rel, BlameOptions{})
	if err != nil || len(working.Lines) != 1 || !working.Lines[0].Uncommitted {
		t.Errorf("working-tree blame = %+v, %v", working.Lines, err)
	}
	empty, err := repo.Blame(ctx, rel, BlameOptions{Contents: []byte{}})
	if err != nil || len(empty.Lines) != 0 {
		t.Errorf("empty supplied content = %+v, %v", empty.Lines, err)
	}
	if _, err := repo.Blame(ctx, "../file", BlameOptions{}); !errors.Is(err, ErrOutsideRepo) {
		t.Errorf("blame outside the repository: %v", err)
	}
}

func TestBlameWhitespaceAndMoves(t *testing.T) {
	repo := newTestRepo(t)
	ctx := t.Context()
	const rel = "destination.txt"
	const source = "source.txt"
	const line = "Long historical source line with sufficient alphanumeric content to detect as a copy."
	putGitFile(t, repo, source, line+"\n")
	putGitFile(t, repo, rel, "normal spacing\n")
	root := historyFixtureCommit(t, repo, "", "root", "")
	putGitFile(t, repo, rel, "normal   spacing\n"+line+"\n")
	repoGit(t, repo, "rm", "--", source)
	tip := historyFixtureCommit(t, repo, "", "move line and indent", "")

	plain, err := repo.Blame(ctx, rel, BlameOptions{Rev: tip})
	if err != nil || len(plain.Lines) != 2 || plain.Lines[0].Commit != tip || plain.Lines[1].Commit != tip {
		t.Fatalf("plain blame = %+v, %v", plain.Lines, err)
	}
	ws, err := repo.Blame(ctx, rel, BlameOptions{Rev: tip, IgnoreWhitespace: true})
	if err != nil || len(ws.Lines) != 2 || ws.Lines[0].Commit != root || ws.Lines[1].Commit != tip {
		t.Fatalf("ignore whitespace blame = %+v, %v", ws.Lines, err)
	}
	moves, err := repo.Blame(ctx, rel, BlameOptions{Rev: tip, DetectMoves: true})
	if err != nil || len(moves.Lines) != 2 || moves.Lines[1] != (BlameLine{Line: 1, Commit: root, OrigPath: source}) {
		t.Fatalf("detect copy blame = %+v, %v", moves.Lines, err)
	}
}
