package lsp

import (
	"path"
	"strings"
)

// RuntimeMisuse reports whether command is a bare language runtime or
// compiler rather than a language server, and returns its display name.
func RuntimeMisuse(command []string) (runtime string, ok bool) {
	if len(command) != 1 {
		return "", false
	}
	// Settings can contain either path separator regardless of the current OS.
	name := strings.ToLower(strings.ReplaceAll(command[0], `\`, "/"))
	if len(name) >= 2 && name[0] >= 'a' && name[0] <= 'z' && name[1] == ':' {
		name = name[2:]
	}
	name = path.Base(name)
	switch ext := path.Ext(name); ext {
	case ".exe", ".cmd", ".bat":
		name = strings.TrimSuffix(name, ext)
	}
	runtime, ok = runtimeNames[name]
	return runtime, ok
}

var runtimeNames = map[string]string{
	"java": "Java", "javac": "Java",
	"python": "Python", "python3": "Python", "py": "Python",
	"node": "Node.js", "nodejs": "Node.js",
	"ruby": "Ruby", "go": "Go", "php": "PHP", "perl": "Perl", "dotnet": ".NET",
	"gcc": "GCC", "g++": "G++", "clang": "Clang", "clang++": "Clang",
	"rustc": "Rust", "cargo": "Rust", "swift": "Swift",
	"kotlin": "Kotlin", "kotlinc": "Kotlin", "scala": "Scala",
	"lua": "Lua", "luajit": "LuaJIT", "elixir": "Elixir", "erl": "Erlang",
	"ghc": "Haskell", "dart": "Dart", "deno": "Deno", "bun": "Bun",
}
