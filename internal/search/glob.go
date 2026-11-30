package search

import (
	"fmt"
	"path"
	"strings"
)

type glob struct {
	parts    []string
	basename bool
	dirOnly  bool
}

type globs []glob

func compileGlobs(patterns []string) (globs, error) {
	var result globs
	for _, pattern := range patterns {
		for _, alternative := range expandGlobBraces(pattern) {
			g, err := parseGlob(alternative)
			if err != nil {
				return nil, fmt.Errorf("search glob %q: %w", pattern, err)
			}
			result = append(result, g)
		}
	}
	return result, nil
}

func parseGlob(pattern string) (glob, error) {
	withoutSuffix := strings.TrimSuffix(pattern, "/")
	g := glob{
		parts:    strings.Split(strings.TrimPrefix(withoutSuffix, "/"), "/"),
		basename: !strings.Contains(withoutSuffix, "/"),
		dirOnly:  pattern != withoutSuffix,
	}
	for _, part := range g.parts {
		if _, err := path.Match(part, ""); err != nil {
			return glob{}, err
		}
	}
	return g, nil
}

func (g globs) matchesPath(rel string, isDir bool) bool {
	if len(g) == 0 || rel == "." || rel == "" {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, pattern := range g {
		if pattern.matches(parts, isDir, true) {
			return true
		}
	}
	return false
}

func (g glob) matches(parts []string, isDir, prefix bool) bool {
	if g.dirOnly && !isDir {
		if !prefix {
			return false
		}
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return false
	}
	if !g.basename {
		return matchGlobParts(g.parts, parts, prefix)
	}
	if !prefix {
		parts = parts[len(parts)-1:]
	}
	for _, part := range parts {
		if ok, _ := path.Match(g.parts[0], part); ok {
			return true
		}
	}
	return false
}

// Backtrack only to the most recent globstar. Earlier globstars matched the
// shortest prefixes, so advancing them cannot make more suffixes available.
func matchGlobParts(pattern, parts []string, prefix bool) bool {
	p, n, star, consumed := 0, 0, -1, 0
	for {
		if p == len(pattern) && (prefix || n == len(parts)) {
			return true
		}
		if p < len(pattern) && pattern[p] == "**" {
			p++
			if p == len(pattern) {
				return n < len(parts)
			}
			star, consumed = p, n
			continue
		}
		if p < len(pattern) && n < len(parts) {
			if ok, _ := path.Match(pattern[p], parts[n]); ok {
				p++
				n++
				continue
			}
		}
		if star < 0 || consumed == len(parts) {
			return false
		}
		consumed++
		p, n = star, consumed
	}
}

// Expand comma-separated alternatives while leaving escapes, character classes
// and braces without a comma intact for path.Match.
func expandGlobBraces(pattern string) []string {
	type group struct {
		start  int
		commas []int
	}
	var groups []group
	inClass := false
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '{':
			if !inClass {
				groups = append(groups, group{start: i})
			}
		case ',':
			if !inClass && len(groups) > 0 {
				top := &groups[len(groups)-1]
				top.commas = append(top.commas, i)
			}
		case '}':
			if inClass || len(groups) == 0 {
				continue
			}
			top := groups[len(groups)-1]
			groups = groups[:len(groups)-1]
			if len(top.commas) > 0 {
				var expanded []string
				start := top.start + 1
				for _, end := range append(top.commas, i) {
					expanded = append(expanded, expandGlobBraces(pattern[:top.start]+pattern[start:end]+pattern[i+1:])...)
					start = end + 1
				}
				return expanded
			}
		}
	}
	return []string{pattern}
}
