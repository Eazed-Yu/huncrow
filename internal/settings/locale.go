package settings

import (
	"errors"
	"strings"
)

func validateLocale(value string, _ []byte) error {
	if value == "" || validLanguageTag(value) {
		return nil
	}
	return errors.New("expected a BCP 47 language tag")
}

// validLanguageTag checks RFC 5646 syntax and does not consult the IANA registry.
func validLanguageTag(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] >= 128 {
			return false
		}
	}
	value = strings.ToLower(value)
	switch value {
	case "en-gb-oed", "i-ami", "i-bnn", "i-default", "i-enochian", "i-hak", "i-klingon", "i-lux",
		"i-mingo", "i-navajo", "i-pwn", "i-tao", "i-tay", "i-tsu", "sgn-be-fr", "sgn-be-nl", "sgn-ch-de":
		return true
	}
	parts := strings.Split(value, "-")
	for _, part := range parts {
		if len(part) == 0 || len(part) > 8 || strings.Trim(part, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
			return false
		}
	}
	language := parts[0]
	if language == "x" {
		return len(parts) > 1
	}
	if len(language) < 2 || !isLetters(language) {
		return false
	}
	return validLanguageSuffix(skipLanguagePrefix(parts))
}

func skipLanguagePrefix(parts []string) []string {
	language, rest := parts[0], parts[1:]
	if len(language) <= 3 {
		for i := 0; i < 3 && len(rest) > 0 && len(rest[0]) == 3 && isLetters(rest[0]); i++ {
			rest = rest[1:]
		}
	}
	if len(rest) > 0 && len(rest[0]) == 4 && isLetters(rest[0]) {
		rest = rest[1:]
	}
	if len(rest) > 0 && isRegion(rest[0]) {
		rest = rest[1:]
	}
	return rest
}

func validLanguageSuffix(parts []string) bool {
	seen := make(map[string]bool)
	for len(parts) > 0 && isVariant(parts[0]) {
		if seen[parts[0]] {
			return false
		}
		seen[parts[0]] = true
		parts = parts[1:]
	}
	for len(parts) > 0 && len(parts[0]) == 1 && parts[0] != "x" {
		if seen[parts[0]] || len(parts) < 2 || len(parts[1]) == 1 {
			return false
		}
		seen[parts[0]] = true
		parts = parts[2:]
		for len(parts) > 0 && len(parts[0]) > 1 {
			parts = parts[1:]
		}
	}
	return len(parts) == 0 || parts[0] == "x" && len(parts) > 1
}

func isLetters(part string) bool {
	return strings.Trim(part, "abcdefghijklmnopqrstuvwxyz") == ""
}

func isRegion(part string) bool {
	return len(part) == 2 && isLetters(part) || len(part) == 3 && strings.Trim(part, "0123456789") == ""
}

func isVariant(part string) bool {
	return len(part) >= 5 || len(part) == 4 && part[0] >= '0' && part[0] <= '9'
}
