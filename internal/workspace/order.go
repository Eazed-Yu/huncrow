package workspace

import (
	"cmp"
	"strings"
)

func compareEntries(a, b Entry) int {
	switch {
	case a.IsDir && !b.IsDir:
		return -1
	case !a.IsDir && b.IsDir:
		return 1
	}
	if order := compareNatural(strings.ToLower(a.Name), strings.ToLower(b.Name)); order != 0 {
		return order
	}
	return strings.Compare(a.Name, b.Name)
}

func compareNatural(a, b string) int {
	for a != "" && b != "" {
		if !isDigit(a[0]) || !isDigit(b[0]) {
			if order := cmp.Compare(a[0], b[0]); order != 0 {
				return order
			}
			a, b = a[1:], b[1:]
			continue
		}
		i, j := digitRun(a), digitRun(b)
		x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
		if order := cmp.Compare(len(x), len(y)); order != 0 {
			return order
		}
		if order := strings.Compare(x, y); order != 0 {
			return order
		}
		a, b = a[i:], b[j:]
	}
	return cmp.Compare(len(a), len(b))
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }

func digitRun(s string) int {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return i
}
