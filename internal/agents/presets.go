package agents

import "github.com/Licoy/huncrow/internal/settings"

// Kind identifies how an agent starts.
type Kind int

const (
	KindNative Kind = iota
	KindAdapter
	KindCustom
)

// Preset describes a built-in agent. Use mutable slices from one goroutine
// at a time unless access is synchronized.
type Preset struct {
	ID, Name  string
	CLI       string
	Kind      Kind
	Args      []string
	Adapter   string
	LoginHint []string
	Homepage  string
}

// Presets returns independent copies of all built-in agents in display order.
func Presets() []Preset {
	return []Preset{
		{
			ID: settings.AIAgentClaudeCode, Name: "Claude Code", CLI: "claude",
			Kind: KindAdapter, Adapter: "claude-agent-acp",
			LoginHint: []string{"claude"}, // Use /login in the interactive CLI.
			Homepage:  "https://code.claude.com/",
		},
		{
			ID: settings.AIAgentCodex, Name: "Codex", CLI: "codex",
			Kind: KindAdapter, Adapter: "codex-acp",
			LoginHint: []string{"codex", "login"},
			Homepage:  "https://developers.openai.com/codex/",
		},
		{
			ID: settings.AIAgentAntigravity, Name: "Antigravity", CLI: "agy",
			Kind: KindNative, Args: []string{"acp"},
			LoginHint: []string{"agy", "acp", "--login"},
			Homepage:  "https://antigravity.google/docs/cli/acp",
		},
		{
			ID: settings.AIAgentOpenCode, Name: "OpenCode", CLI: "opencode",
			Kind: KindNative, Args: []string{"acp"},
			LoginHint: []string{"opencode", "auth", "login"},
			Homepage:  "https://opencode.ai/",
		},
		{
			ID: settings.AIAgentGemini, Name: "Gemini CLI", CLI: "gemini",
			Kind: KindNative, Args: []string{"--acp"},
			LoginHint: []string{"gemini"},
			Homepage:  "https://geminicli.com/",
		},
		{
			ID: settings.AIAgentQwenCode, Name: "Qwen Code", CLI: "qwen",
			Kind: KindNative, Args: []string{"--acp"},
			LoginHint: []string{"qwen"}, // Use /auth in the interactive CLI.
			Homepage:  "https://qwenlm.github.io/qwen-code-docs/en/users/overview/",
		},
		{
			ID: settings.AIAgentCopilot, Name: "GitHub Copilot", CLI: "copilot",
			Kind: KindNative, Args: []string{"--acp"},
			LoginHint: []string{"copilot"}, // Use /login in the interactive CLI.
			Homepage:  "https://github.com/features/copilot/cli/",
		},
		{
			ID: settings.AIAgentKimi, Name: "Kimi CLI", CLI: "kimi",
			Kind: KindNative, Args: []string{"acp"},
			LoginHint: []string{"kimi", "login"},
			Homepage:  "https://moonshotai.github.io/kimi-code/",
		},
	}
}
