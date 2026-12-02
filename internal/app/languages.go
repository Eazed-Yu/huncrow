package app

import (
	"path"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui/editor"
)

var (
	arkTSOnce sync.Once
	arkTSLang *editor.Language
)

type arkTSTokenizer struct {
	base editor.Tokenizer
}

func (t arkTSTokenizer) Tokenize(line string, state uint64, tokens []editor.Token) ([]editor.Token, uint64) {
	n0 := len(tokens)
	tokens, next := t.base.Tokenize(line, state, tokens)
	start := 0
	for i := n0; i < len(tokens); i++ {
		end := tokens[i].End
		if start >= 0 && end <= len(line) && start < end &&
			(tokens[i].Kind == editor.TokenVariable || tokens[i].Kind == editor.TokenText) &&
			line[start:end] == "struct" {
			tokens[i].Kind = editor.TokenKeyword
		}
		start = end
	}
	return tokens, next
}

func arkTSLanguage() *editor.Language {
	arkTSOnce.Do(func() {
		ts := editor.LanguageFor("x.ts")
		if ts == nil {
			return
		}
		lang := *ts
		lang.Name = "ArkTS"
		lang.Extensions = []string{".ets"}
		lang.Filenames = nil
		lang.Interpreters = nil
		if ts.Tokenizer != nil {
			lang.Tokenizer = arkTSTokenizer{base: ts.Tokenizer}
		}
		arkTSLang = &lang
	})
	return arkTSLang
}

func isArkTSPath(filePath string) bool {
	base := path.Base(strings.ReplaceAll(filePath, "\\", "/"))
	return strings.EqualFold(path.Ext(base), ".ets")
}

// languageFor matches editor.LanguageFor and also recognizes .ets files as ArkTS.
func languageFor(filePath string) *editor.Language {
	if isArkTSPath(filePath) {
		return arkTSLanguage()
	}
	return editor.LanguageFor(filePath)
}

// languageForText matches editor.LanguageForText and also recognizes .ets files as ArkTS.
func languageForText(filePath, text string) *editor.Language {
	if isArkTSPath(filePath) {
		return arkTSLanguage()
	}
	return editor.LanguageForText(filePath, text)
}

// allLanguages returns editor.Languages() plus ArkTS for the status bar language menu.
func allLanguages() []*editor.Language {
	base := editor.Languages()
	arkTS := arkTSLanguage()
	out := make([]*editor.Language, len(base), len(base)+1)
	copy(out, base)
	if arkTS != nil {
		out = append(out, arkTS)
	}
	return out
}
