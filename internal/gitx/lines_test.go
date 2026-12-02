package gitx

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"
)

func TestSelectLines(t *testing.T) {
	for _, tt := range []struct {
		name, old, new   string
		selection        []LineSelection
		forward, reverse string
	}{
		{
			name: "empty files", selection: []LineSelection{{}},
		},
		{
			name: "no selection", old: "a\n", new: "b\n",
			forward: "a\n", reverse: "b\n",
		},
		{
			name: "empty ranges do not select a deletion", old: "a\nx\nb\n", new: "a\nb\n",
			selection: []LineSelection{{NewStart: 1, NewEnd: 1}},
			forward:   "a\nx\nb\n", reverse: "a\nb\n",
		},
		{
			name: "add part of a new file", new: "first\nlast",
			selection: []LineSelection{{NewStart: 1, NewEnd: 2}},
			forward:   "last", reverse: "first\n",
		},
		{
			name: "addition at the start", old: "a\nb\n", new: "head\na\nb\ntail\n",
			selection: []LineSelection{{NewEnd: 1}},
			forward:   "head\na\nb\n", reverse: "a\nb\ntail\n",
		},
		{
			name: "new range includes deletion at each boundary", old: "first\na\nb\nlast\n", new: "a\nb\n",
			selection: []LineSelection{{NewEnd: 2}},
			forward:   "a\nb\n", reverse: "first\na\nb\nlast\n",
		},
		{
			name: "choose individual deletions on Old", old: "a\nx\ny\nb\n", new: "a\nb\n",
			selection: []LineSelection{{OldStart: 2, OldEnd: 3}},
			forward:   "a\nx\nb\n", reverse: "a\ny\nb\n",
		},
		{
			name: "nonempty Old range limits deletions to Old coverage", old: "a\nx\ny\nb\n", new: "a\nb\n",
			selection: []LineSelection{{OldStart: 2, OldEnd: 3, NewEnd: 2}},
			forward:   "a\nx\nb\n", reverse: "a\ny\nb\n",
		},
		{
			name: "choose modified pair on New", old: "a\nx\ny\nb", new: "a\np\nq\nb",
			selection: []LineSelection{{NewStart: 2, NewEnd: 3}},
			forward:   "a\nx\nq\nb", reverse: "a\np\ny\nb",
		},
		{
			name: "choose modified pair on Old", old: "a\nx\ny\nb", new: "a\np\nq\nb",
			selection: []LineSelection{{OldStart: 1, OldEnd: 2}},
			forward:   "a\np\ny\nb", reverse: "a\nx\nq\nb",
		},
		{
			name: "select different modified pairs through both sides", old: "a\nx\ny\nb", new: "a\np\nq\nb",
			selection: []LineSelection{{OldStart: 1, OldEnd: 2, NewStart: 2, NewEnd: 3}},
			forward:   "a\np\nq\nb", reverse: "a\nx\ny\nb",
		},
		{
			name: "select independent sides of an unequal replacement", old: "a\nx\ny\nb\n", new: "a\np\nq\nr\nb\n",
			selection: []LineSelection{{OldStart: 1, OldEnd: 2, NewStart: 2, NewEnd: 4}},
			forward:   "a\ny\nq\nr\nb\n", reverse: "a\nx\np\nb\n",
		},
		{
			name: "New-only selector in an unequal replacement", old: "a\nx\ny\nb\n", new: "a\np\nq\nr\nb\n",
			selection: []LineSelection{{NewStart: 1, NewEnd: 2}},
			forward:   "a\nx\np\ny\nb\n", reverse: "a\nq\nr\nb\n",
		},
		{
			name: "use original coordinates for multiple selections", old: "first\na\nx\nb\ny\nlast\n", new: "a\np\nb\nq\nlast\ntail\n",
			selection: []LineSelection{{NewStart: 5, NewEnd: 6}, {OldEnd: 1}, {OldStart: 4, OldEnd: 5}},
			forward:   "a\nx\nb\nq\nlast\ntail\n", reverse: "first\na\np\nb\ny\nlast\n",
		},
		{
			name: "selection on unchanged lines", old: "a\nx\nb\n", new: "a\ny\nb\n",
			selection: []LineSelection{{OldEnd: 1, NewEnd: 1}},
			forward:   "a\nx\nb\n", reverse: "a\ny\nb\n",
		},
		{
			name: "use the same alignment in reverse when shortest paths tie", old: "a\nb\n", new: "b\na\n",
			selection: []LineSelection{{NewEnd: 1}},
			forward:   "b\n", reverse: "a\nb\na\n",
		},
		{
			name: "preserve CRLF and a missing final newline", old: "a\r\nold\r\nlast", new: "a\r\nnew\r\nlast\r\nextra",
			selection: []LineSelection{{NewStart: 1, NewEnd: 2}},
			forward:   "a\r\nnew\r\nlast", reverse: "a\r\nold\r\nlast\r\nextra",
		},
		{
			name: "add after an unterminated line using its matching CRLF", old: "a\nlast", new: "a\nlast\r\nextra",
			selection: []LineSelection{{NewStart: 2, NewEnd: 3}},
			forward:   "a\nlast\r\nextra", reverse: "a\nlast\r\n",
		},
		{
			name: "restore a deletion after an unterminated line", old: "a\r\nlast\r\nback", new: "a\r\nlast",
			selection: []LineSelection{{OldStart: 2, OldEnd: 3}},
			forward:   "a\r\nlast\r\n", reverse: "a\r\nlast\r\nback",
		},
		{
			name: "preserve separations when a sole line becomes interior", old: "old", new: "next\r\nlast",
			selection: []LineSelection{{NewEnd: 1}},
			forward:   "old\r\nnext\r\n", reverse: "last",
		},
		{
			name: "select one line-ending-only change", old: "a\r\nb", new: "a\nb\n",
			selection: []LineSelection{{NewStart: 1, NewEnd: 2}},
			forward:   "a\r\nb\n", reverse: "a\nb",
		},
		{
			name: "replace a final line consisting of a bare CR", old: "a\n\r", new: "a\nx\n",
			selection: []LineSelection{{NewStart: 1, NewEnd: 2}},
			forward:   "a\nx\n", reverse: "a\n\r",
		},
		{
			name: "delete an unterminated file consisting of a bare CR", old: "\r",
			selection: []LineSelection{{OldEnd: 1}},
			reverse:   "\r",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			old, new := []byte(tt.old), []byte(tt.new)
			if got := string(SelectLines(old, new, tt.selection)); got != tt.forward {
				t.Fatalf("SelectLines() = %q, want %q", got, tt.forward)
			}
			if got := string(selectLines(old, new, tt.selection, true)); got != tt.reverse {
				t.Fatalf("reverse selection = %q, want %q", got, tt.reverse)
			}
			if string(old) != tt.old || string(new) != tt.new {
				t.Fatal("selecting lines changed the input")
			}
		})
	}
}

func TestSelectLinesFullAndEmptySelections(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	for range 500 {
		old, new := randomSelectionText(rng), randomSelectionText(rng)
		full := []LineSelection{{OldEnd: countSelectionLines(old), NewEnd: countSelectionLines(new)}}
		if got := SelectLines(old, new, full); !bytes.Equal(got, new) {
			t.Fatalf("full selection from %q to %q yielded %q", old, new, got)
		}
		if got := selectLines(old, new, full, true); !bytes.Equal(got, old) {
			t.Fatalf("full reverse selection from %q to %q yielded %q", old, new, got)
		}
		if got := SelectLines(old, new, nil); !bytes.Equal(got, old) {
			t.Fatalf("empty selection from %q to %q yielded %q", old, new, got)
		}
		if got := selectLines(old, new, []LineSelection{{}}, true); !bytes.Equal(got, new) {
			t.Fatalf("empty reverse selection from %q to %q yielded %q", old, new, got)
		}
	}
}

func randomSelectionText(rng *rand.Rand) []byte {
	contents := []string{"a", "b", "c\rd", "", "\r"}
	endings := []string{"\n", "\r\n"}
	var text strings.Builder
	count := rng.Intn(75)
	for i := range count {
		text.WriteString(contents[rng.Intn(len(contents))])
		if i < count-1 || rng.Intn(2) == 0 {
			text.WriteString(endings[rng.Intn(len(endings))])
		}
	}
	return []byte(text.String())
}

func countSelectionLines(text []byte) int {
	count := bytes.Count(text, []byte{'\n'})
	if len(text) > 0 && text[len(text)-1] != '\n' {
		count++
	}
	return count
}
