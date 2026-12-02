package shellenv

import (
	"errors"
	"strings"
)

// SplitCommandLine splits a command line into arguments using POSIX shell
// quoting rules: single quotes, double quotes with backslash escapes, and
// backslash escapes outside quotes. It does not expand variables or globs.
func SplitCommandLine(s string) ([]string, error) {
	var args []string
	var arg strings.Builder
	var quote byte
	haveArg := false
	for i := 0; i < len(s); i++ {
		char := s[i]
		switch {
		case char == '\\' && quote != '\'':
			if i+1 == len(s) {
				return nil, errors.New("trailing backslash")
			}
			next := s[i+1]
			if next == '\n' {
				i++
				continue
			}
			if quote == 0 || strings.ContainsRune("\"\\$`", rune(next)) {
				i++
				char = next
			}
		case quote != 0 && char == quote:
			quote = 0
			continue
		case quote == 0 && (char == '\'' || char == '"'):
			quote = char
			haveArg = true
			continue
		case quote == 0 && (char == ' ' || char == '\t' || char == '\n'):
			if haveArg {
				args = append(args, arg.String())
				arg.Reset()
				haveArg = false
			}
			continue
		}
		arg.WriteByte(char)
		haveArg = true
	}
	if quote != 0 {
		return nil, errors.New("unclosed quote")
	}
	if haveArg {
		args = append(args, arg.String())
	}
	return args, nil
}

// JoinCommandLine quotes args so that SplitCommandLine returns them unchanged.
func JoinCommandLine(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "" || strings.ContainsAny(arg, " \t\r\n\\\"'`$;&|()<>{}[]*?!#~") {
			arg = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
		}
		quoted = append(quoted, arg)
	}
	return strings.Join(quoted, " ")
}
