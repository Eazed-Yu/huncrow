package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestMerge3(t *testing.T) {
	for _, tt := range []struct {
		name, base, ours, theirs string
		kinds                    []ChunkKind
	}{
		{name: "empty"},
		{name: "unchanged", base: "a\nb", ours: "a\nb", theirs: "a\nb", kinds: []ChunkKind{ChunkSame}},
		{name: "ours", base: "a\nb\nc\n", ours: "a\n", theirs: "a\nb\nc\n", kinds: []ChunkKind{ChunkSame, ChunkOurs}},
		{name: "theirs", base: "a\n", ours: "a\n", theirs: "b\na\n", kinds: []ChunkKind{ChunkTheirs, ChunkSame}},
		{name: "both", base: "a\nb\n", ours: "a\nx\n", theirs: "a\nx\n", kinds: []ChunkKind{ChunkSame, ChunkBoth}},
		{name: "both delete", base: "a\n", kinds: []ChunkKind{ChunkBoth}},
		{name: "conflict", base: "a\nb\n", ours: "a\nx\n", theirs: "a\ny\n", kinds: []ChunkKind{ChunkSame, ChunkConflict}},
		{name: "same insertion point", ours: "x\n", theirs: "y\n", kinds: []ChunkKind{ChunkConflict}},
		{name: "adjacent replacements", base: "a\nb\n", ours: "A\nb\n", theirs: "a\nB\n", kinds: []ChunkKind{ChunkOurs, ChunkTheirs}},
		{name: "insertion before replacement", base: "a\nb\n", ours: "A\nb\n", theirs: "x\na\nb\n", kinds: []ChunkKind{ChunkTheirs, ChunkOurs, ChunkSame}},
		{name: "distinct insertion before deletion", base: "a\nb\nc\n", ours: "a\nc\n", theirs: "a\nx\nb\nc\n", kinds: []ChunkKind{ChunkSame, ChunkTheirs, ChunkOurs, ChunkSame}},
		{name: "insertion after replacement", base: "a\nb\n", ours: "A\nb\n", theirs: "a\nx\nb\n", kinds: []ChunkKind{ChunkOurs, ChunkTheirs, ChunkSame}},
		{name: "insertion inside deletion", base: "a\nb\nc\n", ours: "c\n", theirs: "a\nx\nb\nc\n", kinds: []ChunkKind{ChunkConflict, ChunkSame}},
		{name: "transitive overlap", base: "a\nb\nc\nd\ne\nf\n", ours: "ab\nc\nde\nf\n", theirs: "a\nbcd\ne\nf\n", kinds: []ChunkKind{ChunkConflict, ChunkSame}},
		{name: "first and last", base: "a\nb\nc", ours: "x\na\nb\nc", theirs: "a\nb\ny", kinds: []ChunkKind{ChunkOurs, ChunkSame, ChunkTheirs}},
		{name: "both insert at end", base: "a\n", ours: "a\nx\n", theirs: "a\ny", kinds: []ChunkKind{ChunkSame, ChunkConflict}},
		{name: "line ending is a change", base: "a\n", ours: "a", theirs: "a\n", kinds: []ChunkKind{ChunkOurs}},
		{name: "unterminated line meets insertion", base: "a\n", ours: "a", theirs: "a\ny\n", kinds: []ChunkKind{ChunkConflict}},
		{name: "reverse unterminated line meets insertion", base: "a\n", ours: "a\ny\n", theirs: "a", kinds: []ChunkKind{ChunkConflict}},
		{name: "CRLF unchanged around edit", base: "a\r\nb\r\nc\r\n", ours: "a\r\nx\r\nc\r\n", theirs: "a\r\nb\r\nc\r\n", kinds: []ChunkKind{ChunkSame, ChunkOurs, ChunkSame}},
		{name: "CRLF conversion is a change", base: "a\r\n", ours: "a\n", theirs: "a\r\n", kinds: []ChunkKind{ChunkOurs}},
		{name: "embedded CR is significant", base: "a\rb\n", ours: "ab\n", theirs: "a\rb\n", kinds: []ChunkKind{ChunkOurs}},
		{name: "repeated lines", base: "a\nr\nr\nb\n", ours: "A\nr\nr\nb\n", theirs: "a\nr\nr\nB\n", kinds: []ChunkKind{ChunkOurs, ChunkSame, ChunkTheirs}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			chunks := Merge3([]byte(tt.base), []byte(tt.ours), []byte(tt.theirs))
			checkMergeChunks(t, chunks, tt.base, tt.ours, tt.theirs)
			var kinds []ChunkKind
			for _, chunk := range chunks {
				kinds = append(kinds, chunk.Kind)
			}
			if !slices.Equal(kinds, tt.kinds) {
				t.Fatalf("kinds = %v, want %v; chunks: %+v", kinds, tt.kinds, chunks)
			}
		})
	}
}

func checkMergeChunks(t *testing.T, chunks []Chunk, texts ...string) {
	t.Helper()
	var pos [3]int
	var lines [3][]string
	for i, text := range texts {
		lines[i] = splitSelectionLines(text)
	}
	for _, chunk := range chunks {
		start := [3]int{chunk.BaseStart, chunk.OursStart, chunk.TheirsStart}
		end := [3]int{chunk.BaseEnd, chunk.OursEnd, chunk.TheirsEnd}
		if pos != start || start == end {
			t.Fatalf("chunk %+v does not advance from %v", chunk, pos)
		}
		for i := range pos {
			if start[i] > end[i] || end[i] > len(lines[i]) {
				t.Fatalf("invalid chunk range %+v for side %d with %d lines", chunk, i, len(lines[i]))
			}
		}
		pos = end
	}
	if want := [3]int{len(lines[0]), len(lines[1]), len(lines[2])}; pos != want {
		t.Fatalf("covered %v lines, want %v", pos, want)
	}
}

func TestMerge3MatchesGit(t *testing.T) {
	repo := newTestRepo(t)
	rng := rand.New(rand.NewPCG(17, 4))
	var clean, conflicted int
	for sample := range 120 {
		baseLines := make([]string, 8+rng.IntN(4))
		for i := range baseLines {
			baseLines[i] = fmt.Sprintf("base %d\n", i)
		}
		base := strings.Join(baseLines, "")
		ours, theirs := randomMergeText(rng, baseLines, "ours"), randomMergeText(rng, baseLines, "theirs")
		if sample%3 == 0 {
			// Preserve the middle anchors when generating independent edits.
			ours = randomMergeText(rng, baseLines[:3], "ours") + strings.Join(baseLines[3:], "")
			theirs = strings.Join(baseLines[:6], "") + randomMergeText(rng, baseLines[6:], "theirs")
		}
		want, err := gitMergeFile(t, repo, [3]string{base, ours, theirs})
		result := ResolveSimple([]byte(base), []byte(ours), []byte(theirs))
		checkMergeChunks(t, result.Chunks, base, ours, theirs)
		if err != nil {
			exit, ok := errors.AsType[*exec.ExitError](err)
			if !ok || exit.ExitCode() < 1 || exit.ExitCode() > 127 || len(ConflictMarkers(want)) == 0 {
				t.Fatalf("sample %d: git merge-file: %v (%q)", sample, err, want)
			}
			conflicted++
			continue
		}
		clean++
		for _, chunk := range result.Chunks {
			if chunk.Kind == ChunkConflict {
				t.Fatalf("sample %d: Git merged cleanly, got conflict chunks %+v; base %q, ours %q, theirs %q", sample, result.Chunks, base, ours, theirs)
			}
		}
		if got := bytes.Join(result.Resolved, nil); !bytes.Equal(got, want) {
			t.Fatalf("sample %d: got %q, Git returned %q", sample, got, want)
		}
	}
	if clean < 30 || conflicted < 10 {
		t.Fatalf("insufficient Git samples: %d clean, %d conflicted", clean, conflicted)
	}
	t.Logf("Git comparison: %d clean, %d conflicted samples", clean, conflicted)
}

func TestMerge3RepeatedLinesMatchGit(t *testing.T) {
	repo := newTestRepo(t)
	for _, tt := range []struct {
		name, base, ours, theirs string
	}{
		{
			name:   "both delete the same repeated line",
			base:   "x\nx\ny\nx\ny\ny\nx\nx\n",
			ours:   "x\nx\ny\nx\ny\ny\nx\n",
			theirs: "x\nx\nx\ny\ny\nx\n",
		},
		{
			name:   "both insert the same repeated line",
			base:   "x\nx\ny\nx\ny\ny\nx\n",
			ours:   "x\nx\ny\nx\ny\ny\nx\nx\n",
			theirs: "x\nx\nx\ny\ny\nx\nx\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want, err := gitMergeFile(t, repo, [3]string{tt.base, tt.ours, tt.theirs})
			if err != nil || string(want) != tt.theirs {
				t.Fatalf("git merge-file returned %q, %v; want %q", want, err, tt.theirs)
			}
			result := ResolveSimple([]byte(tt.base), []byte(tt.ours), []byte(tt.theirs))
			checkMergeChunks(t, result.Chunks, tt.base, tt.ours, tt.theirs)
			for _, chunk := range result.Chunks {
				if chunk.Kind == ChunkConflict {
					t.Fatalf("Git merged cleanly, got conflict chunk %+v", chunk)
				}
			}
			if got := bytes.Join(result.Resolved, nil); !bytes.Equal(got, want) {
				t.Fatalf("got %q, Git returned %q", got, want)
			}
		})
	}
}

func TestMerge3AmbiguousRepeatedAnchor(t *testing.T) {
	base := "x\nx\ny\nx\ny\ny\nx\nx\n"
	deleted := "x\nx\nx\ny\ny\nx\nx\n"
	moved := "x\nx\nx\ny\nx\ny\nfalse\nx\nx\n"
	for _, sides := range [][2]string{{deleted, moved}, {moved, deleted}} {
		result := ResolveSimple([]byte(base), []byte(sides[0]), []byte(sides[1]))
		checkMergeChunks(t, result.Chunks, base, sides[0], sides[1])
		var unresolved int
		for i, chunk := range result.Chunks {
			if chunk.Kind == ChunkConflict && result.Resolved[i] == nil {
				unresolved++
			}
		}
		if unresolved != 1 {
			t.Fatalf("expected one unresolved repeated-line conflict, got %+v", result)
		}
	}
}

func gitMergeFile(t *testing.T, repo *Repo, texts [3]string) ([]byte, error) {
	t.Helper()
	for i, name := range []string{"base", "ours", "theirs"} {
		putGitFile(t, repo, name, texts[i])
	}
	return repo.run(t.Context(), "merge-file", "-p", "--diff3", "ours", "base", "theirs")
}

func randomMergeText(rng *rand.Rand, lines []string, side string) string {
	var text strings.Builder
	for _, line := range lines {
		switch rng.IntN(8) {
		case 0:
			continue
		case 1:
			text.WriteString(side + " replaces " + line)
		case 2:
			text.WriteString(side + " inserts before " + line)
			text.WriteString(line)
		case 3:
			text.WriteString("shared edit " + line)
		default:
			text.WriteString(line)
		}
	}
	return text.String()
}

func TestResolveSimple(t *testing.T) {
	for _, tt := range []struct {
		name, base, ours, theirs string
		want                     []string
		unresolved               bool
	}{
		{name: "unchanged lines", base: "a\nb", ours: "a\nb", theirs: "a\nb", want: []string{"a\nb"}},
		{name: "both delete produces empty resolution", base: "a\n", want: []string{""}},
		{name: "adjacent independent changes", base: "a\nb\n", ours: "a\n", theirs: "A\nb\n", want: []string{"A\n", ""}},
		{name: "trailing spaces", base: "a\n", ours: "b  \n", theirs: "b\t\n", want: []string{"b  \n"}},
		{name: "trailing spaces CRLF", base: "a\r\n", ours: "b  \r\n", theirs: "b\t\r\n", want: []string{"b  \r\n"}},
		{name: "trailing spaces unterminated", base: "a", ours: "b  ", theirs: "b\t", want: []string{"b  "}},
		{name: "leading spaces", base: "a\n", ours: " b\n", theirs: "b\n", unresolved: true},
		{name: "internal spaces", base: "a\n", ours: "b c\n", theirs: "bc\n", unresolved: true},
		{name: "different final newline", base: "a\n", ours: "b\n", theirs: "b", unresolved: true},
		{name: "different newline format", base: "a\n", ours: "b\r\n", theirs: "b\n", unresolved: true},
		{name: "ours contains theirs", base: "a\n", ours: "before\nb\nafter\n", theirs: "b\n", want: []string{"before\nb\nafter\n"}},
		{name: "theirs contains ours", base: "a\n", ours: "b\n", theirs: "before\nb\nafter\n", want: []string{"before\nb\nafter\n"}},
		{name: "contains complete unterminated line", base: "a\n", ours: "b", theirs: "before\nb", want: []string{"before\nb"}},
		{name: "contains partial line", base: "a\n", ours: "b\n", theirs: "ab\n", unresolved: true},
		{name: "contains partial unterminated line", base: "a\n", ours: "b", theirs: "ab", unresolved: true},
		{name: "unterminated prefix", base: "a\n", ours: "b", theirs: "before\nbc", unresolved: true},
		{name: "contains non-contiguous lines", base: "a\n", ours: "b\nc\n", theirs: "b\nbetween\nc\n", unresolved: true},
		{name: "delete versus edit", base: "a\n", theirs: "b\n", unresolved: true},
		{name: "insert both in order", base: "a\n", ours: "x\na\n", theirs: "y\na\n", want: []string{"x\ny\n", "a\n"}},
		{name: "insert one contains the other", ours: "x\n", theirs: "x\ny\n", want: []string{"x\ny\n"}},
		{name: "insert both with overlap", ours: "x\ny\n", theirs: "y\nz\n", unresolved: true},
		{name: "insert both whitespace-equivalent overlap", ours: "x\ny \n", theirs: "y\r\nz\n", unresolved: true},
		{name: "insert both ours lacks a separator", ours: "x", theirs: "y\n", unresolved: true},
		{name: "insert both theirs may lack a final separator", ours: "x\n", theirs: "y", want: []string{"x\ny"}},
		{name: "do not append to unterminated line", base: "line\n", ours: "line", theirs: "line\nappend\n", unresolved: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveSimple([]byte(tt.base), []byte(tt.ours), []byte(tt.theirs))
			if len(got.Resolved) != len(got.Chunks) {
				t.Fatalf("resolution count %d differs from chunk count %d", len(got.Resolved), len(got.Chunks))
			}
			if tt.unresolved {
				if len(got.Chunks) != 1 || got.Chunks[0].Kind != ChunkConflict || got.Resolved[0] != nil {
					t.Fatalf("expected one unresolved conflict, got %+v", got)
				}
				return
			}
			if len(got.Resolved) != len(tt.want) {
				t.Fatalf("resolved %q, want %q", got.Resolved, tt.want)
			}
			for i, want := range tt.want {
				if got.Resolved[i] == nil || string(got.Resolved[i]) != want {
					t.Fatalf("resolution %d = %#v, want %q", i, got.Resolved[i], want)
				}
			}
		})
	}
}
