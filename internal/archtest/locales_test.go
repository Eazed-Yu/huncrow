package archtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocaleKeys(t *testing.T) {
	source := readLocale(t, "en.json")
	for key := range source {
		if strings.HasPrefix(key, "@") {
			continue
		}
		var meta struct{ Description string }
		raw, ok := source["@"+key]
		if !ok {
			t.Errorf("en.json: missing @%s metadata", key)
			continue
		}
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Errorf("en.json: invalid @%s metadata: %v", key, err)
			continue
		}
		if strings.TrimSpace(meta.Description) == "" {
			t.Errorf("en.json: @%s description is empty", key)
		}
	}

	for _, name := range []string{"zh-Hans.json", "zh-Hant.json"} {
		t.Run(name, func(t *testing.T) {
			checkLocaleKeys(t, name, source)
		})
	}
}

func checkLocaleKeys(t *testing.T, name string, source map[string]json.RawMessage) {
	t.Helper()
	locale := readLocale(t, name)
	for key := range source {
		if _, ok := locale[key]; !ok && !strings.HasPrefix(key, "@") {
			t.Errorf("%s: missing message key %q from en.json", name, key)
		}
	}
	for key := range locale {
		if _, ok := source[key]; !ok && !strings.HasPrefix(key, "@") {
			t.Errorf("%s: unexpected message key %q", name, key)
		}
	}
}

func readLocale(t *testing.T, name string) map[string]json.RawMessage {
	t.Helper()
	path := filepath.Join(repoRoot, "locales", name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	if catalog == nil {
		t.Fatalf("decode %s: expected a JSON object", path)
	}
	return catalog
}
