package shellenv

import (
	"slices"
	"testing"
)

func TestSplitCommandLine(t *testing.T) {
	tests := []struct {
		line string
		want []string
	}{
		{" \t\n ", nil},
		{"gopls\tserve", []string{"gopls", "serve"}},
		{`exec "two words" 'three words' four\ words "" ''`, []string{"exec", "two words", "three words", "four words", "", ""}},
		{`pre"mid"'post' \' \" \\`, []string{"premidpost", "'", `"`, `\`}},
		{"\"a\\qb \\' \\\" \\\\ \\$ \\`\"", []string{"a\\qb \\' \" \\ $ `"}},
		{`'$HOME \a' $HOME *.lua`, []string{`$HOME \a`, "$HOME", "*.lua"}},
		{"one\\\ntwo \"three\\\nfour\" 'five\\\nsix'", []string{"onetwo", "threefour", "five\\\nsix"}},
		{"\\\n x", []string{"x"}},
	}
	for _, test := range tests {
		got, err := SplitCommandLine(test.line)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("SplitCommandLine(%q) = %q, %v, want %q", test.line, got, err, test.want)
		}
	}
	for _, line := range []string{"foo'", "foo\"", "foo\\", "\"foo\\", "\"foo\\\""} {
		if got, err := SplitCommandLine(line); err == nil {
			t.Errorf("SplitCommandLine(%q) = %q, want error", line, got)
		}
	}
}

func TestJoinCommandLineRoundTrip(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{""},
		{"gopls", "serve", "--mode=stdio"},
		{`C:\Program Files\lsp.exe`, "both'quotes\"", "line\nbreak", "tab\tspaced", "中文", "`glob*`", "$HOME", "\\"},
		{" ", "\r\n", "\x00", string([]byte{0xff})},
	} {
		joined := JoinCommandLine(args)
		got, err := SplitCommandLine(joined)
		if err != nil || !slices.Equal(got, args) {
			t.Errorf("SplitCommandLine(JoinCommandLine(%q)) = %q, %v, joined = %q", args, got, err, joined)
		}
	}
}
