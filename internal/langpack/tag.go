package langpack

import "strings"

const (
	tagLetters = "abcdefghijklmnopqrstuvwxyz"
	tagDigits  = "0123456789"
)

// validTag checks RFC 5646 syntax and subtag uniqueness without consulting a registry.
func validTag(tag string) bool {
	if strings.Trim(tag, tagLetters+"ABCDEFGHIJKLMNOPQRSTUVWXYZ"+tagDigits+"-") != "" {
		return false
	}
	tag = strings.ToLower(tag)
	// Regular grandfathered tags already match the normal grammar.
	switch tag {
	case "en-gb-oed", "i-ami", "i-bnn", "i-default", "i-enochian", "i-hak", "i-klingon", "i-lux",
		"i-mingo", "i-navajo", "i-pwn", "i-tao", "i-tay", "i-tsu", "sgn-be-fr", "sgn-be-nl", "sgn-ch-de":
		return true
	}
	parts := strings.Split(tag, "-")
	for _, part := range parts {
		if len(part) == 0 || len(part) > 8 {
			return false
		}
	}
	language := parts[0]
	if language == "x" {
		return len(parts) > 1
	}
	if len(language) < 2 || strings.Trim(language, tagLetters) != "" {
		return false
	}
	return validTagSuffix(skipTagPrefix(parts))
}

func skipTagPrefix(parts []string) []string {
	language, rest := parts[0], parts[1:]
	if len(language) <= 3 {
		for i := 0; i < 3 && len(rest) > 0 && isLetterSubtag(rest[0], 3); i++ {
			rest = rest[1:]
		}
	}
	if len(rest) > 0 && isLetterSubtag(rest[0], 4) {
		rest = rest[1:]
	}
	if len(rest) > 0 && isRegionSubtag(rest[0]) {
		rest = rest[1:]
	}
	return rest
}

func isLetterSubtag(part string, length int) bool {
	return len(part) == length && strings.Trim(part, tagLetters) == ""
}

func isRegionSubtag(part string) bool {
	return isLetterSubtag(part, 2) || len(part) == 3 && strings.Trim(part, tagDigits) == ""
}

func isVariantSubtag(part string) bool {
	return len(part) >= 5 || (len(part) == 4 && part[0] >= '0' && part[0] <= '9')
}

func validTagSuffix(parts []string) bool {
	seen := make(map[string]bool)
	for len(parts) > 0 && isVariantSubtag(parts[0]) {
		if seen[parts[0]] {
			return false
		}
		seen[parts[0]] = true
		parts = parts[1:]
	}
	return validTagExtensions(parts)
}

func validTagExtensions(parts []string) bool {
	var seen [128]bool
	for len(parts) > 0 {
		singleton := parts[0]
		if singleton == "x" {
			return len(parts) > 1
		}
		if len(singleton) != 1 || len(parts) < 2 || len(parts[1]) < 2 {
			return false
		}
		if seen[singleton[0]] {
			return false
		}
		seen[singleton[0]] = true
		parts = parts[2:]
		for len(parts) > 0 && len(parts[0]) > 1 {
			parts = parts[1:]
		}
	}
	return true
}
