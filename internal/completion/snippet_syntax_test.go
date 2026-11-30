package completion

import "testing"

func TestValidateSnippet(t *testing.T) {
	tests := []struct {
		name string
		body string
		bad  bool
	}{
		{name: "text", body: "case 1: { mismatched code ) ]"},
		{name: "linked tab stops", body: "$1 ${1} ${2:value} $1 $0"},
		{name: "opening brace in text", body: "if (${1:condition}) {"},
		{name: "closing brace in text", body: "    $0\n}"},
		{name: "tabs in nested defaults", body: "${1:outer ${2:inner}} ${0:end}"},
		{name: "variables", body: "$TM_FILENAME ${TM_FILENAME_BASE} ${TM_SELECTED_TEXT:$1} $0"},
		{name: "escape syntax characters", body: "\\$0 ${1:\\} \\\\ \\${literal\\}} $0"},
		{name: "large tab stop", body: "$18446744073709551615"},
		{name: "empty reference", body: "${}", bad: true},
		{name: "empty tab stop", body: "${:default}", bad: true},
		{name: "bare dollar", body: "$", bad: true},
		{name: "negative tab stop", body: "$-1", bad: true},
		{name: "negative braced tab stop", body: "${-1:default}", bad: true},
		{name: "malformed tab stop", body: "${1bad}", bad: true},
		{name: "overflowing tab stop", body: "$18446744073709551616", bad: true},
		{name: "unclosed braced tab stop", body: "${1", bad: true},
		{name: "unclosed default", body: "${1:default", bad: true},
		{name: "unclosed nested default", body: "${1:outer ${2:inner}", bad: true},
		{name: "escaped closing brace", body: "${1:default\\}", bad: true},
		{name: "repeated final tab stop", body: "$0 ${0}", bad: true},
		{name: "repeated final tab stop in defaults", body: "${1:$0} ${00:end}", bad: true},
		{name: "unsupported choice", body: "${1|one,two|}", bad: true},
		{name: "unsupported transform", body: "${1/(.*)/$1/}", bad: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateSnippet(tt.body); (err != nil) != tt.bad {
				t.Errorf("validateSnippet(%q) = %v, invalid = %v", tt.body, err, tt.bad)
			}
		})
	}
}
