// Package aibrands embeds LobeHub's original AI brand artwork (see NOTICE)
// for agents and models, drawn as native bitmaps without tinting.
package aibrands

import (
	"embed"
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/settings"
)

// files is the selected artwork, scaled to 64px (see NOTICE).
//
//go:embed png/light/*.png png/dark/*.png
var files embed.FS

// Icon is one brand's artwork for each theme, decoded on first use. It is
// safe for concurrent use.
type Icon struct {
	Name        string
	light, dark func() *ui.Bitmap
}

// Light is the artwork for the light theme.
func (i *Icon) Light() *ui.Bitmap { return i.light() }

// Dark is the artwork for the dark theme.
func (i *Icon) Dark() *ui.Bitmap { return i.dark() }

// For returns the artwork for the light or dark theme.
func (i *Icon) For(dark bool) *ui.Bitmap {
	if dark {
		return i.dark()
	}
	return i.light()
}

var brands = loadBrands()

func loadBrands() map[string]*Icon {
	entries, err := files.ReadDir("png/light")
	if err != nil {
		panic(err)
	}
	all := make(map[string]*Icon, len(entries))
	for _, entry := range entries {
		name := strings.TrimSuffix(strings.TrimSuffix(entry.Name(), ".png"), "-color")
		all[name] = &Icon{Name: name, light: lazy("light", entry.Name()), dark: lazy("dark", entry.Name())}
	}
	return all
}

func lazy(theme, name string) func() *ui.Bitmap {
	return sync.OnceValue(func() *ui.Bitmap {
		path := "png/" + theme + "/" + name
		data, err := files.ReadFile(path)
		if err != nil {
			panic(err)
		}
		bitmap, err := ui.DecodeBitmap(data)
		if err != nil {
			panic(fmt.Errorf("AI brand %s: %w", path, err))
		}
		return bitmap
	})
}

// agentBrands maps the agent presets (internal/agents) to their brand.
var agentBrands = map[string]string{
	settings.AIAgentClaudeCode:  "claudecode",
	settings.AIAgentCodex:       "codex",
	settings.AIAgentAntigravity: "antigravity",
	settings.AIAgentOpenCode:    "opencode",
	settings.AIAgentGemini:      "geminicli",
	settings.AIAgentQwenCode:    "qwen",
	settings.AIAgentCopilot:     "githubcopilot",
	settings.AIAgentKimi:        "kimi",
}

// Agent is the brand of an agent preset, or nil for a custom agent.
func Agent(id string) *Icon {
	return brands[agentBrands[id]]
}

// modelFamilies maps leading words of model IDs and display names to brands.
var modelFamilies = []struct{ brand, prefixes string }{
	{"openai", "gpt|chatgpt|o1|o3|o4|o5|codex"},
	{"claude", "claude|opus|sonnet|haiku|fable"},
	{"gemini", "gemini"}, {"gemma", "gemma"},
	{"deepseek", "deepseek"}, {"qwen", "qwen|qwq|qvq"}, {"grok", "grok"},
	{"meta", "llama|meta-llama"}, {"mistral", "mistral|mixtral|codestral|magistral|devstral|ministral|pixtral"},
	{"kimi", "kimi|moonshot"}, {"chatglm", "glm|chatglm"}, {"minimax", "minimax"},
	{"doubao", "doubao"}, {"cohere", "command-r|command-a"}, {"perplexity", "sonar"},
}

// Model is the brand of a model from its ACP value or display name, or nil
// when neither names a known family. Organization prefixes ("openai/gpt-5")
// are ignored.
func Model(value, name string) *Icon {
	for _, s := range []string{value, name} {
		s = strings.ToLower(strings.TrimSpace(s))
		s = s[strings.LastIndex(s, "/")+1:]
		for _, family := range modelFamilies {
			for _, prefix := range strings.Split(family.prefixes, "|") {
				if hasWordPrefix(s, prefix) {
					return brands[family.brand]
				}
			}
		}
	}
	return nil
}

// hasWordPrefix reports whether s starts with prefix followed by the end or
// a non-letter, so "o3-mini" matches "o3" but "opencode" does not match "o".
func hasWordPrefix(s, prefix string) bool {
	if !strings.HasPrefix(s, prefix) {
		return false
	}
	rest := s[len(prefix):]
	return rest == "" || !(rest[0] >= 'a' && rest[0] <= 'z')
}
