package langpack

import "testing"

func TestValidTag(t *testing.T) {
	tests := []struct {
		tag  string
		want bool
	}{
		{"fr", true},
		{"pt-BR", true},
		{"zh-Hant-HK", true},
		{"zH-hAnT-hK", true},
		{"abcd", true},
		{"abcdefgh", true},
		{"es-419", true},
		{"zh-cmn-yue-nan-Hant-TW", true},
		{"de-1901-1996", true},
		{"sl-rozaj-biske", true},
		{"en-9a00", true},
		{"en-a-bc-0-12-u-abcdefgh", true},
		{"en-1901-a-1901-x-a-1901-1901", true},
		{"X-a-abcdefgh-x", true},
		{"I-KLINGON", true},
		{"en-GB-oed", true},
		{"sgn-CH-DE", true},
		{"zh-min-nan", true},
		{"", false},
		{"-fr", false},
		{"fr-", false},
		{"fr--FR", false},
		{"français", false},
		{"fr_FR", false},
		{"fr FR", false},
		{"fr.json", false},
		{"Ko", false},
		{"en-\xff", false},
		{"f", false},
		{"f1", false},
		{"abcdefghi", false},
		{"abcd-abc", false},
		{"zh-cmn-yue-nan-hak", false},
		{"zh-Hant-cmn", false},
		{"zh-HK-Hant", false},
		{"zh-Hant-Latn", false},
		{"en-US-GB", false},
		{"en-4A9", false},
		{"en-ab12", false},
		{"en-1901-US", false},
		{"en-1901-1901", false},
		{"sl-rozaj-ROZAJ", false},
		{"en-a", false},
		{"en-a-b-cd", false},
		{"en-a-abcdefghi", false},
		{"en-a-bc-A-cd", false},
		{"en-0-bc-0-cd", false},
		{"en-a-x-cd", false},
		{"en-x", false},
		{"x", false},
		{"x-abcdefghi", false},
		{"i-unknown", false},
		{"i-klingon-US", false},
	}
	for _, tt := range tests {
		if got := validTag(tt.tag); got != tt.want {
			t.Errorf("validTag(%q) = %t, want %t", tt.tag, got, tt.want)
		}
	}
}
