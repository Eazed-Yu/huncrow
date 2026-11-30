package keymap

import (
	"fmt"
	"strings"
	"unicode"
)

// Context holds the values of identifiers in When expressions. Callers must
// synchronize writes with any use of the map.
type Context map[string]bool

type condition func(Context) bool

type whenParser struct {
	rest string
	err  error
}

func parseWhen(expression string) (condition, error) {
	if expression == "" {
		return func(Context) bool { return true }, nil
	}
	parser := whenParser{rest: expression}
	matches := parser.or()
	if parser.err != nil {
		return nil, parser.err
	}
	if strings.TrimSpace(parser.rest) != "" {
		return nil, fmt.Errorf("unexpected input in when expression: %q", parser.rest)
	}
	return matches, nil
}

func (p *whenParser) or() condition {
	first := p.and()
	if !p.take("||") {
		return first
	}
	terms := []condition{first, p.and()}
	for p.take("||") {
		terms = append(terms, p.and())
	}
	return func(ctx Context) bool {
		for _, term := range terms {
			if term(ctx) {
				return true
			}
		}
		return false
	}
}

func (p *whenParser) and() condition {
	first := p.unary()
	if !p.take("&&") {
		return first
	}
	terms := []condition{first, p.unary()}
	for p.take("&&") {
		terms = append(terms, p.unary())
	}
	return func(ctx Context) bool {
		for _, term := range terms {
			if !term(ctx) {
				return false
			}
		}
		return true
	}
}

func (p *whenParser) unary() condition {
	if p.take("!") {
		term := p.unary()
		return func(ctx Context) bool { return !term(ctx) }
	}
	if p.take("(") {
		term := p.or()
		if !p.take(")") && p.err == nil {
			p.err = fmt.Errorf("expected ')' in when expression before %q", p.rest)
		}
		return term
	}
	name := p.rest
	p.rest = strings.TrimLeftFunc(p.rest, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_'
	})
	name = name[:len(name)-len(p.rest)]
	if name == "" {
		p.err = fmt.Errorf("expected identifier in when expression before %q", p.rest)
		return nil
	}
	return func(ctx Context) bool { return ctx[name] }
}

func (p *whenParser) take(token string) bool {
	if p.err != nil {
		return false
	}
	p.rest = strings.TrimLeftFunc(p.rest, unicode.IsSpace)
	rest, ok := strings.CutPrefix(p.rest, token)
	p.rest = rest
	return ok
}
