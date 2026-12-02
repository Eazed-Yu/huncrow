package app

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/gitx"
)

// MyGo delivers exact Buffer edits to the highlighter. Tracking them
// alongside syntax avoids guessing which copy of identical lines moved.
type mergeEditHighlighter struct {
	editor.Highlighter
	model *mergeModel
}

func (h *mergeEditHighlighter) Edit(old, next editor.Snapshot, changes []editor.Change) {
	h.Highlighter.Edit(old, next, changes)
	h.model.followEdits(old, next, changes)
}

func (m *gitMergeTab) setResultLanguage(indent editor.IndentStyle) {
	lang := editor.Language{}
	if m.language != nil {
		lang = *m.language
	}
	lang.HardTabs = indent == editor.IndentTabs
	base, tokenizer := lang.Highlighter, lang.Tokenizer
	if tokenizer == nil {
		tokenizer = editor.TokenizerFunc(func(_ string, _ uint64, tokens []editor.Token) ([]editor.Token, uint64) {
			return tokens, 0
		})
	}
	model := m.model
	lang.Highlighter = func(text editor.Snapshot, invalidate func()) editor.Highlighter {
		if base != nil {
			return &mergeEditHighlighter{Highlighter: base(text, invalidate), model: model}
		}
		return &mergeEditHighlighter{Highlighter: editor.NewTokenHighlighter(tokenizer, text), model: model}
	}
	m.buffer().SetLanguage(&lang)
}

func (m *gitMergeTab) syncResultEdits() {
	if m.model.seenVersion == m.buffer().Version() {
		return
	}
	// SetScrollY synchronizes the editor, and its highlighter, to the
	// current buffer before applying the scroll position.
	result := m.views[mergeResult]
	result.SetScrollY(result.ScrollY())
	m.model.syncManual()
}

type mergeLineEdit struct {
	old, next mergeRange
}

func (m *mergeModel) followEdits(old, next editor.Snapshot, changes []editor.Change) {
	if old.Version() != m.seenVersion || next.Version() <= m.seenVersion {
		return
	}
	text := next.String()
	offsets := mergeOffsets(text)
	oldCount, nextCount := len(m.offsets[mergeResult])-1, len(offsets)-1
	var edits []mergeLineEdit
	for _, change := range changes {
		edit := lineEdit(old, next, change, oldCount, nextCount)
		if i := len(edits) - 1; i >= 0 && (edits[i].old.end > edit.old.start || edits[i].next.end > edit.next.start) {
			edits[i].old.end = max(edits[i].old.end, edit.old.end)
			edits[i].next.end = max(edits[i].next.end, edit.next.end)
		} else {
			edits = append(edits, edit)
		}
	}
	if len(m.blocks) == 0 && len(edits) > 0 {
		m.blocks = append(m.blocks, mergeBlock{})
		m.simple = append(m.simple, nil)
	}
	for i := len(edits) - 1; i >= 0; i-- {
		m.trackEdit(edits[i].old, edits[i].next.count())
	}
	m.text[mergeResult], m.offsets[mergeResult], m.seenVersion = text, offsets, next.Version()
	m.reconcileManualBlocks()
}

func lineEdit(old, next editor.Snapshot, change editor.Change, oldCount, nextCount int) mergeLineEdit {
	a := mergeRange{old.LineOf(change.OldStart), old.LineOf(change.OldEnd)}
	b := mergeRange{next.LineOf(change.NewStart), next.LineOf(change.NewEnd)}
	if change.OldEnd == old.LineStart(a.end) && change.NewEnd == next.LineStart(b.end) {
		return mergeLineEdit{a, b}
	}
	a.end, b.end = min(oldCount, a.end+1), min(nextCount, b.end+1)
	return mergeLineEdit{a, b}
}

// Reconcile exact versions after a manual edit, including native Undo and
// Redo. Arbitrary edited text stays protected from block-level replacement.
func (m *mergeModel) reconcileManualBlocks() {
	m.changed = false
	for i := range m.blocks {
		b := &m.blocks[i]
		if b.edited && b.kind != gitx.ChunkSame {
			m.recognizeBlockText(b)
		}
		m.changed = m.changed || b.automatic || b.choice != [3]mergeChoice{}
	}
}

func (m *mergeModel) recognizeBlockText(b *mergeBlock) {
	result := m.blockText(b, mergeResult)
	ours, theirs := m.blockText(b, mergeOurs), m.blockText(b, mergeTheirs)
	combined := ours + theirs
	if ours != "" && theirs != "" && !strings.HasSuffix(ours, "\n") {
		combined = ours + "\n" + theirs
	}
	var choice [3]mergeChoice
	switch {
	case result == b.base:
	case b.supports(mergeOurs) && result == ours:
		choice[mergeOurs] = mergeTake
	case b.supports(mergeTheirs) && result == theirs:
		choice[mergeTheirs] = mergeTake
	case b.kind == gitx.ChunkConflict && result == combined:
		choice[mergeOurs], choice[mergeTheirs] = mergeTake, mergeTake
	default:
		return
	}
	b.choice, b.edited, b.automatic = choice, false, false
}
