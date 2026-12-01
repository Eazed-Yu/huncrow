package colortheme

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

type semanticRule struct {
	selector string
	color    Color
}

type semanticRules []semanticRule

func (rules *semanticRules) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	open, err := dec.Token()
	if err != nil {
		return err
	}
	if open != json.Delim('{') {
		return errors.New("semanticTokenColors must be an object")
	}
	ordered := make(semanticRules, 0)
	for dec.More() {
		selector, err := dec.Token()
		if err != nil {
			return err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if color, ok := semanticForeground(raw); ok {
			ordered = append(ordered, semanticRule{selector.(string), color})
		}
	}
	*rules = ordered
	return nil
}

func semanticForeground(raw json.RawMessage) (Color, bool) {
	if text, ok := jsonString(raw); ok {
		return ParseHex(text)
	}
	var style vscodeColorValues
	if len(raw) != 0 && raw[0] == '{' && json.Unmarshal(raw, &style) == nil {
		return ParseHex(style["foreground"])
	}
	return Color{}, false
}

type syntaxBinding struct {
	field         *Color
	scopes        []string
	semanticTypes []string
}

func syntaxBindings(s *Syntax) []syntaxBinding {
	return []syntaxBinding{
		{&s.Keyword, []string{"keyword", "storage", "entity.name.tag"}, []string{"keyword"}},
		{&s.Function, []string{"entity.name.function", "support.function", "meta.function-call", "variable.function"}, []string{"function", "method", "macro"}},
		{&s.Type, []string{"entity.name.type", "entity.name.class", "entity.name.struct", "entity.name.interface", "entity.name.enum", "support.type", "support.class", "storage.type"}, []string{"type", "class", "struct", "interface", "enum", "typeParameter"}},
		{&s.String, []string{"string", "constant.character.escape"}, []string{"string", "regexp"}},
		{&s.Number, []string{"constant", "support.constant"}, []string{"number", "enumMember"}},
		{&s.Comment, []string{"comment", "punctuation.definition.comment"}, []string{"comment"}},
		{&s.Punct, []string{"punctuation", "keyword.operator"}, []string{"operator", "punctuation"}},
		{&s.Field, []string{"variable.other.property", "variable.other.member", "support.variable.property", "support.type.property-name", "meta.object-literal.key", "entity.name.field", "entity.name.property", "entity.other.attribute-name"}, []string{"property", "field"}},
	}
}

func applySyntaxColors(s *Syntax, tokens []textMateRule, semantic semanticRules) {
	bindings := syntaxBindings(s)
	scores := make([]int, len(bindings))
	for _, rule := range tokens {
		applyTextMateRule(bindings, scores, rule)
	}
	for i, field := range bindings {
		if scores[i] == 0 {
			if color, ok := semanticMatch(semantic, field.semanticTypes); ok {
				*field.field = color
			}
		}
	}
}

func applyTextMateRule(bindings []syntaxBinding, scores []int, rule textMateRule) {
	color, ok := ParseHex(rule.Settings["foreground"])
	if !ok {
		return
	}
	for _, group := range rule.Scope {
		for selector := range strings.SplitSeq(group, ",") {
			index, score := textMateMatch(bindings, selector)
			if index >= 0 && score >= scores[index] {
				*bindings[index].field = color
				scores[index] = score
			}
		}
	}
}

func textMateMatch(bindings []syntaxBinding, selector string) (index, specificity int) {
	// In the app's global buckets, the last positive scope represents the
	// token. Surrounding language scopes and exclusions cannot be retained.
	positive, _, _ := strings.Cut(selector, " -")
	terms := strings.Fields(positive)
	if len(terms) == 0 {
		return -1, 0
	}
	scope := strings.TrimPrefix(strings.TrimPrefix(terms[len(terms)-1], "L:"), "R:")
	index, longest := -1, 0
	for i, field := range bindings {
		for _, prefix := range field.scopes {
			if len(prefix) > longest && (scope == prefix || strings.HasPrefix(scope, prefix+".")) {
				index, longest = i, len(prefix)
			}
		}
	}
	return index, strings.Count(scope, ".") + 1
}

func semanticMatch(rules semanticRules, types []string) (Color, bool) {
	var color Color
	score := -1
	for _, rule := range rules {
		match := semanticScore(rule.selector, types)
		if match >= 0 && match >= score {
			color, score = rule.color, match
		}
	}
	return color, score >= 0
}

func semanticScore(selector string, types []string) int {
	if selector == "*" {
		return 0
	}
	classifier, _, languageSpecific := strings.Cut(selector, ":")
	token, _, modifierSpecific := strings.Cut(classifier, ".")
	index := slices.Index(types, token)
	if index < 0 {
		return -1
	}
	// Prefer generic rules for these language-independent token buckets.
	score := len(types) - index
	if !languageSpecific && !modifierSpecific {
		score += len(types)
	}
	return score
}
