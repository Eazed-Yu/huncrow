package theme

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// Editor returns the code editor's colors in p: the editor on the base,
// the caret in the accent, and the syntax colors of the design system.
func Editor(p *Palette) *editor.Theme {
	s := p.Syntax
	t := &editor.Theme{
		Background:        p.Base,
		Text:              p.Text,
		LineNumber:        p.Text3,
		ActiveLineNumber:  p.Text,
		ActiveLine:        p.CurLine,
		Selection:         p.Select,
		InactiveSelection: p.Hover,
		Cursor:            p.Accent,
		IndentGuide:       p.Guide,
		ActiveIndentGuide: p.Line,
		WrapGuide:         p.Guide,
		Whitespace:        p.Text3.Alpha(0.5),
		Error:             p.Deleted,
		Warning:           p.Warning,
		Info:              p.Info,
		Hint:              p.Hint,
		Added:             p.Added,
		Deleted:           p.Deleted,
		Modified:          p.Modified,
	}
	for kind, c := range map[editor.TokenKind]ui.Color{
		editor.TokenKeyword:     s.Keyword,
		editor.TokenFunction:    s.Function,
		editor.TokenType:        s.Type,
		editor.TokenString:      s.String,
		editor.TokenEscape:      s.String,
		editor.TokenRegexp:      s.String,
		editor.TokenNumber:      s.Number,
		editor.TokenConstant:    s.Number,
		editor.TokenComment:     s.Comment,
		editor.TokenOperator:    s.Punct,
		editor.TokenPunctuation: s.Punct,
		editor.TokenProperty:    s.Field,
		editor.TokenVariable:    p.Text,
		editor.TokenTag:         s.Keyword,
		editor.TokenAttribute:   s.Type,
		editor.TokenMeta:        s.Comment,
		editor.TokenHeading:     s.Function,
		editor.TokenLink:        s.Function,
		editor.TokenCode:        s.String,
		editor.TokenInserted:    p.Added,
		editor.TokenDeleted:     p.Deleted,
		editor.TokenInvalid:     p.Deleted,
	} {
		t.Tokens[kind] = editor.TokenStyle{Color: c}
	}
	t.Tokens[editor.TokenComment] = editor.TokenStyle{Color: s.Comment, Italic: true}
	t.Tokens[editor.TokenHeading] = editor.TokenStyle{Color: s.Function, Bold: true}
	t.Tokens[editor.TokenStrong] = editor.TokenStyle{Bold: true}
	t.Tokens[editor.TokenEmphasis] = editor.TokenStyle{Italic: true}
	return t
}

// Tree returns the theme of a tree of rows, as the file tree, built on
// the window's theme base: selected rows sit on the translucent accent with
// accent foreground, and the pointer's row uses the hover gray.
func Tree(base *ui.Theme, p *Palette) *ui.Theme {
	t := *base
	t.Accent = p.Select
	t.InactiveAccent = t.Accent
	t.AccentText = p.AccentText
	t.SurfaceHover = p.Hover
	t.Background = p.Base
	t.Radius = RadiusS
	return &t
}
