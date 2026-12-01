package cli

import (
	"errors"
	"strings"
	"testing"
)

func TestShellCommandQuoting(t *testing.T) {
	for _, tt := range []struct {
		value, shell, appleLiteral string
	}{
		{"", "''", ``},
		{"普通 path $*`", "'普通 path $*`'", "普通 path $*`"},
		{`a'b"c\d`, `'a'\''b"c\d'`, `a'b\"c\\d`},
		{"a\nb\rc\td", "'a\nb\rc\td'", `a\nb\rc\td`},
	} {
		if got := shellQuote(tt.value); got != tt.shell {
			t.Errorf("shellQuote(%q) = %q, want %q", tt.value, got, tt.shell)
		}
		want := `do shell script "` + tt.appleLiteral + `" with administrator privileges`
		if got := administratorAppleScript(tt.value); got != want {
			t.Errorf("administratorAppleScript(%q) = %q, want %q", tt.value, got, want)
		}
	}
}

func TestShellCommandAuthorizationErrors(t *testing.T) {
	cause := errors.New("exit status 1")
	if err := osascriptError([]byte("6:13: execution error: User canceled. (-128)\n"), cause); !errors.Is(err, ErrCanceled) {
		t.Fatalf("canceled authorization = %v, want ErrCanceled", err)
	}
	diagnostic := "0:20: execution error: authorization denied (-60005)"
	if err := osascriptError([]byte(diagnostic), cause); !errors.Is(err, cause) || !strings.Contains(err.Error(), diagnostic) {
		t.Fatalf("other authorization failure = %v, want original cause and diagnostic", err)
	}
}
