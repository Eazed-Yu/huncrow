package colortheme

import (
	"bytes"
	"strings"
	"testing"
)

func TestUnmarshalJSONC(t *testing.T) {
	data := []byte("\xef\xbb\xbf" + `{
		// URLs and comment markers inside strings remain intact.
		"url": "https://host/path/*a*/?text=\"quoted\\text\"",
		"items": [true, {"key": "// value",}, /* suffix */ ],
		"null": null,
	} // trailing comment`)
	original := bytes.Clone(data)
	var result struct {
		URL   string
		Items []any
	}
	if err := unmarshalJSONC(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.URL != `https://host/path/*a*/?text="quoted\text"` || len(result.Items) != 2 {
		t.Fatalf("parsed %#v", result)
	}
	if result.Items[0] != true || result.Items[1].(map[string]any)["key"] != "// value" {
		t.Fatalf("parsed items %#v", result.Items)
	}
	if !bytes.Equal(data, original) {
		t.Fatal("unmarshalJSONC modified the input")
	}
}

func TestJSONCRejectsMalformedInput(t *testing.T) {
	for _, data := range []string{
		`{,}`, `[/* comment */,]`, `[1,,]`, `{"a":,}`,
		`{"a": true/* comment */false}`, `{"a":"bad\\}`, `{"a":1} {}`,
	} {
		t.Run(data, func(t *testing.T) {
			var result any
			if err := unmarshalJSONC([]byte(data), &result); err == nil {
				t.Fatalf("accepted %q", data)
			}
		})
	}
	var result any
	if err := unmarshalJSONC([]byte(`{} /* unclosed`), &result); err == nil || !strings.Contains(err.Error(), "unterminated block comment") {
		t.Fatalf("unterminated block comment error = %v", err)
	}
}
