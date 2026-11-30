package lsp

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// ServerSpec describes a language server and how to launch it.
type ServerSpec struct {
	Name        string
	Languages   []string
	Command     []string
	RootMarkers []string
	InitOptions json.RawMessage
	InstallHint string
}

// Builtin returns the default language server specifications.
func Builtin() []ServerSpec {
	return []ServerSpec{
		{
			Name: "gopls", Languages: []string{"go"}, Command: []string{"gopls"},
			RootMarkers: []string{"go.mod"}, InstallHint: "go install golang.org/x/tools/gopls@latest",
		},
		{
			Name: "typescript-language-server", Languages: []string{"typescript", "typescriptreact", "javascript", "javascriptreact"},
			Command: []string{"typescript-language-server", "--stdio"}, RootMarkers: []string{"package.json", "tsconfig.json"},
			InstallHint: "npm install -g typescript typescript-language-server",
		},
		{
			Name: "pyright", Languages: []string{"python"}, Command: []string{"pyright-langserver", "--stdio"},
			RootMarkers: []string{"pyproject.toml", "setup.py"}, InstallHint: "npm install -g pyright",
		},
		{
			Name: "rust-analyzer", Languages: []string{"rust"}, Command: []string{"rust-analyzer"},
			RootMarkers: []string{"Cargo.toml"}, InstallHint: "rustup component add rust-analyzer",
		},
		{
			Name: "clangd", Languages: []string{"c", "cpp"}, Command: []string{"clangd"},
			RootMarkers: []string{"compile_commands.json", ".clangd"}, InstallHint: "brew install llvm",
		},
	}
}

// LanguageForPath returns the LSP language ID inferred from a file extension.
func LanguageForPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "typescriptreact"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "javascriptreact"
	case ".py":
		return "python"
	case ".rs":
		return "rust"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".cxx", ".hpp", ".hh":
		return "cpp"
	default:
		return ""
	}
}
