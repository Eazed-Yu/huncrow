package lsp

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestBuiltinRegistry(t *testing.T) {
	specs := Builtin()
	if len(specs) != 5 {
		t.Fatalf("Builtin returned %d specifications, want 5", len(specs))
	}
	wantCommands := [][]string{{"gopls"}, {"typescript-language-server", "--stdio"}, {"pyright-langserver", "--stdio"}, {"rust-analyzer"}, {"clangd"}}
	wantMarkers := [][]string{{"go.mod"}, {"package.json", "tsconfig.json"}, {"pyproject.toml", "setup.py"}, {"Cargo.toml"}, {"compile_commands.json", ".clangd"}}
	for i, s := range specs {
		if !slices.Equal(s.Command, wantCommands[i]) || !slices.Equal(s.RootMarkers, wantMarkers[i]) || s.InstallHint == "" {
			t.Errorf("incomplete specification for %q: %+v", s.Name, s)
		}
	}
	specs[0].Languages[0] = "modified"
	if Builtin()[0].Languages[0] != "go" {
		t.Fatal("Builtin shares mutable storage")
	}
}

func TestLanguageForPath(t *testing.T) {
	for ext, want := range map[string]string{
		".go": "go", ".ts": "typescript", ".tsx": "typescriptreact", ".js": "javascript", ".jsx": "javascriptreact",
		".mjs": "javascript", ".cjs": "javascript", ".py": "python", ".rs": "rust", ".c": "c", ".h": "c",
		".cc": "cpp", ".cpp": "cpp", ".cxx": "cpp", ".hpp": "cpp", ".hh": "cpp", ".CPP": "cpp",
		".unhandled": "", "": "",
	} {
		if got := LanguageForPath(filepath.Join("nested", "example"+ext)); got != want {
			t.Errorf("extension %q: got %q, want %q", ext, got, want)
		}
	}
}
