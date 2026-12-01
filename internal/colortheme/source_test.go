package colortheme

import "testing"

func TestParseSource(t *testing.T) {
	for _, test := range []struct {
		input string
		want  SourceRef
	}{
		{"https://vscodethemes.com/e/Publisher.theme/ocean-sky", SourceRef{Kind: "vscodethemes", Publisher: "Publisher", Extension: "theme", ThemeSlug: "ocean-sky"}},
		{"vscodethemes.com/e/pub.theme", SourceRef{Kind: "vscodethemes", Publisher: "pub", Extension: "theme"}},
		{"https://vscodethemes.com/e/pub.json", SourceRef{Kind: "vscodethemes", Publisher: "pub", Extension: "json"}},
		{"https://vscodethemes.com/e/pub.theme/Ocean%20Sky.json", SourceRef{Kind: "vscodethemes", Publisher: "pub", Extension: "theme", ThemeSlug: "Ocean Sky.json"}},
		{"https://marketplace.visualstudio.com/items?itemName=pub.ocean-sky&ssr=false", SourceRef{Kind: "marketplace", Publisher: "pub", Extension: "ocean-sky"}},
		{"https://open-vsx.org/extension/pub/ocean-sky/", SourceRef{Kind: "openvsx", Publisher: "pub", Extension: "ocean-sky"}},
		{"  pub.ocean-sky  ", SourceRef{Kind: "extension", Publisher: "pub", Extension: "ocean-sky"}},
		{"https://cdn.example.com/Some%20Theme.JSON?token=a%2Fb#part", SourceRef{Kind: "direct", DirectURL: "https://cdn.example.com/Some%20Theme.JSON?token=a%2Fb#part"}},
		{"http://127.0.0.1:4200/download.VsIx?raw=1", SourceRef{Kind: "direct", DirectURL: "http://127.0.0.1:4200/download.VsIx?raw=1"}},
		{"https://open-vsx.org/assets/pack.vsix", SourceRef{Kind: "direct", DirectURL: "https://open-vsx.org/assets/pack.vsix"}},
	} {
		if got, err := ParseSource(test.input); got != test.want || err != nil {
			t.Errorf("ParseSource(%q) = %+v, %v, want %+v", test.input, got, err, test.want)
		}
	}
}

func TestParseSourceRejectsInvalidInputs(t *testing.T) {
	for _, input := range []string{
		"  ", "invalid", "pub.ext.extra", "pub. ext", "../pack.vsix", "pub/ext",
		"file:///some/theme.json", "https:///theme.json", "https://host:99999/theme.json", "https://host/%00theme.json",
		"https://name:secret@cdn.example.com/theme.json", "https://vscodethemes.com@other.example/e/pub.ext",
		"https://vscodethemes.com.other.example/e/pub.ext/slug", "https://host/download?file=theme.json",
		"https://vscodethemes.com/e/pub.ext/one/two", "https://vscodethemes.com/e/pub.ext/%2e%2e",
		"https://vscodethemes.com/e/pub.ext%2fslug", "https://marketplace.visualstudio.com/items?itemName=pub.ext&itemName=other.ext",
		"https://marketplace.visualstudio.com/other?itemName=pub.ext", "https://open-vsx.org/extension/pub/%2e%2e",
	} {
		if got, err := ParseSource(input); got != (SourceRef{}) || err == nil {
			t.Errorf("ParseSource(%q) = %+v, %v, want error", input, got, err)
		}
	}
}
