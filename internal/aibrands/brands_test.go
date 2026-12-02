package aibrands

import (
	"testing"

	"github.com/Licoy/huncrow/internal/agents"
)

func TestEveryPresetHasBrand(t *testing.T) {
	for _, p := range agents.Presets() {
		if Agent(p.ID) == nil {
			t.Errorf("preset %q has no brand", p.ID)
		}
	}
	if Agent("my-agent") != nil {
		t.Error("custom agent got a brand")
	}
}

func TestModel(t *testing.T) {
	cases := []struct{ value, name, want string }{
		{"gpt-6.2-sol", "", "openai"},
		{"openai/o3-mini", "", "openai"},
		{"default", "Claude Opus 5.5", "claude"},
		{"sonnet[1m]", "Sonnet (1M context)", "claude"},
		{"gemini-4-neon", "Gemini 4 Neon", "gemini"},
		{"x", "Gemini 4 Neon", "gemini"},
		{"Qwen3-Coder", "", "qwen"},
		{"glm-5", "", "chatglm"},
		{"orchestrator-neon", "Orchestrator (Neon)", ""},
		{"opencode", "", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		got := ""
		if icon := Model(c.value, c.name); icon != nil {
			got = icon.Name
		}
		if got != c.want {
			t.Errorf("Model(%q, %q) = %q, want %q", c.value, c.name, got, c.want)
		}
	}
}

func TestArtworkDecodes(t *testing.T) {
	if len(brands) == 0 {
		t.Fatal("no brands embedded")
	}
	for name, icon := range brands {
		for _, dark := range []bool{false, true} {
			if b := icon.For(dark); b == nil {
				t.Errorf("%s (dark=%t) did not decode", name, dark)
			}
		}
	}
}
