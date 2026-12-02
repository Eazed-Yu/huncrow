package outline

import (
	"testing"

	"github.com/Licoy/huncrow/internal/lsp"
)

func TestFromLSP(t *testing.T) {
	text := "package a\r\n\rtype T struct{}\nfunc (T) M() {}\n"
	tStart := len("package a\r\n\r")
	mStart := tStart + len("type T struct{}\n")
	got := FromLSP([]lsp.DocumentSymbol{{
		Name: "T", Detail: "struct", Kind: 23,
		Range:     lsp.Range{Start: tStart, End: len(text)},
		Selection: lsp.Range{Start: tStart + 5, End: tStart + 6},
		Children: []lsp.DocumentSymbol{{
			Name: "M", Kind: 6,
			Range:     lsp.Range{Start: mStart, End: mStart + 15},
			Selection: lsp.Range{Start: mStart + 9, End: mStart + 10},
		}},
	}, {Name: "odd", Kind: 99, Selection: lsp.Range{Start: 0, End: 1}}}, text)

	if len(got) != 2 || len(got[0].Children) != 1 {
		t.Fatalf("got %+v", got)
	}
	T, M := got[0], got[0].Children[0]
	if T.Name != "T" || T.Detail != "struct" || T.Kind != KindStruct || T.Line != 3 ||
		T.Select != (Range{tStart + 5, tStart + 6}) || T.Range != (Range{tStart, len(text)}) {
		t.Errorf("T = %+v", T)
	}
	if M.Kind != KindMethod || M.Line != 4 || M.Children != nil {
		t.Errorf("M = %+v", M)
	}
	if got[1].Kind != KindUnknown || got[1].Line != 1 {
		t.Errorf("odd = %+v", got[1])
	}
	if FromLSP(nil, text) != nil {
		t.Error("nil symbols should convert to nil")
	}
}
